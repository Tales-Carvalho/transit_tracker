package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"io"
	"log"
	"net/http"
	"sort"
	"strconv"
	"time"

	"github.com/MobilityData/gtfs-realtime-bindings/golang/gtfs"
	_ "github.com/go-sql-driver/mysql"
	"google.golang.org/protobuf/proto"

	"github.com/Tales-Carvalho/transit_tracker/db/gtfsdb"
)

// TODO: cutoff the daily base timetable at 4AM instead of 12AM

const gtfsRtUrl = "http://gtfs.edmonton.ca/tmgtfsrealtimewebservice/tripupdate/tripupdates.pb"

// const dbConnStr = "gtfs_user:@unix(/run/mysqld/mysqld.sock)/gtfs_ets?parseTime=true"

const dbConnStr = "gtfs_user:gtfs@tcp(db:3306)/gtfs_db?parseTime=true"

const tripUpdatesExpiration = time.Duration(30 * time.Second)

const ServerPort = 8080

func main() {

	mux := http.NewServeMux()

	mux.Handle("/", http.FileServer(http.Dir("./static")))
	mux.Handle("/next_buses", &getNextBusesHandler{})

	log.Println("Server open in port", ServerPort)
	http.ListenAndServe(":"+strconv.Itoa(ServerPort), mux)
}

type NextBusParams struct {
	RouteID         string
	DepartureStopID string
	ArrivalStopID   string
}

type NextBus struct {
	RouteID                    string
	DepartureStopID            string
	ArrivalStopID              string
	DepartureScheduledTimeUnix int64
	DepartureTimeUnix          int64
	DepartureLastUpdateUnix    uint64
	ArrivalScheduledTimeUnix   int64
	ArrivalTimeUnix            int64
	ArrivalLastUpdateUnix      uint64
}

// type RequestParams struct {
// 	CurretTimeUnix     int64 `json:"currentTimeUnix"`
// 	NumBuses           int   `json:"numBuses"`
// 	MinimumTimeLeftMin int64 `json:"minimumTimeLeftMin"`
// }

type getNextBusesHandler struct{}

func (h *getNextBusesHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		return
	}
	// var requestParams RequestParams
	// if err := json.NewDecoder(r.Body).Decode(&requestParams); err != nil {
	// 	log.Println(err.Error())
	// 	w.WriteHeader(http.StatusBadRequest)
	// 	w.Write([]byte("Invalid request body"))
	// 	return
	// }
	nextBuses, err := getNextBuses([]NextBusParams{
		{RouteID: "002", DepartureStopID: "1673", ArrivalStopID: "5216"},
		{RouteID: "900X", DepartureStopID: "1673", ArrivalStopID: "5840"},
	}, 3, 7)
	if err != nil {
		log.Println(err.Error())
		w.WriteHeader(http.StatusInternalServerError)
		w.Write([]byte(err.Error()))
		return
	}
	w.Header().Add("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(nextBuses); err != nil {
		log.Println(err.Error())
	}
}

func parseGTFSTimeDuration(stringDuration string) (time.Duration, error) {
	convertedDuration := stringDuration[:2] + "h" + stringDuration[3:5] + "m" + stringDuration[6:] + "s"
	return time.ParseDuration(convertedDuration)
}

var cachedBaseTimetables = map[gtfsdb.GetDayTimetableOfBusParams][]gtfsdb.GetDayTimetableOfBusRow{}

func getBaseTimetablesFromDB(nextBusesParams []NextBusParams, currentLocalTime *time.Time) (map[string]NextBus, error) {
	baseTimetables := map[string]NextBus{}

	ctx := context.Background()

	db, err := sql.Open("mysql", dbConnStr)
	if err != nil {
		return map[string]NextBus{}, err
	}
	defer db.Close()

	queries := gtfsdb.New(db)

	// Offset by -4h as the schedule changes near 4AM
	offsetTime := currentLocalTime.Add(time.Duration(-4) * time.Hour)
	today := time.Date(offsetTime.Year(), offsetTime.Month(), offsetTime.Day(), 0, 0, 0, 0, offsetTime.Location())
	date := offsetTime.Format("20060102")

	for _, nextBusParams := range nextBusesParams {
		queryParam := gtfsdb.GetDayTimetableOfBusParams{
			RouteID:         nextBusParams.RouteID,
			DepartureStopID: nextBusParams.DepartureStopID,
			ArrivalStopID:   nextBusParams.ArrivalStopID,
			Date:            date,
		}
		queryResults, ok := cachedBaseTimetables[queryParam]
		if !ok {
			log.Println("Querying timetables in DB for", queryParam)
			queryResults, err = queries.GetDayTimetableOfBus(ctx, queryParam)
			if err != nil {
				return map[string]NextBus{}, err
			}
			cachedBaseTimetables[queryParam] = queryResults
		}
		for _, queryResult := range queryResults {
			departureTimeDuration, err := parseGTFSTimeDuration(queryResult.DepartureTime)
			if err != nil {
				return map[string]NextBus{}, err
			}
			arrivalTimeDuration, err := parseGTFSTimeDuration(queryResult.ArrivalTime)
			if err != nil {
				return map[string]NextBus{}, err
			}
			baseTimetables[queryResult.TripID] = NextBus{
				RouteID:                    nextBusParams.RouteID,
				DepartureStopID:            nextBusParams.DepartureStopID,
				ArrivalStopID:              nextBusParams.ArrivalStopID,
				DepartureTimeUnix:          today.Add(departureTimeDuration).Unix(),
				DepartureScheduledTimeUnix: today.Add(departureTimeDuration).Unix(),
				ArrivalTimeUnix:            today.Add(arrivalTimeDuration).Unix(),
				ArrivalScheduledTimeUnix:   today.Add(arrivalTimeDuration).Unix(),
				DepartureLastUpdateUnix:    0,
				ArrivalLastUpdateUnix:      0,
			}
		}
	}

	return baseTimetables, nil
}

var cachedTripUpdates = []*gtfs.TripUpdate{}
var lastUpdatedTripUpdates = int64(0)

func getTripUpdates() ([]*gtfs.TripUpdate, error) {
	tripUpdates := []*gtfs.TripUpdate{}

	client := &http.Client{}

	req, err := http.NewRequest("GET", gtfsRtUrl, nil)
	// req.SetBasicAuth(username, password)
	resp, err := client.Do(req)
	if err != nil {
		return []*gtfs.TripUpdate{}, err
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return []*gtfs.TripUpdate{}, err
	}

	feed := gtfs.FeedMessage{}
	err = proto.Unmarshal(body, &feed)
	if err != nil {
		return []*gtfs.TripUpdate{}, err
	}

	for _, entity := range feed.Entity {
		tripUpdate := entity.GetTripUpdate()
		if tripUpdate != nil {
			tripUpdates = append(tripUpdates, tripUpdate)
		}
	}
	return tripUpdates, nil
}

func getNextBuses(
	nextBusesParams []NextBusParams,
	numBuses int,
	minimumTimeLeftMinutes int64,
) ([]NextBus, error) {
	currentLocalTime := time.Now()

	nextBusesMap, err := getBaseTimetablesFromDB(nextBusesParams, &currentLocalTime)
	if err != nil {
		return []NextBus{}, err
	}

	if currentLocalTime.Add(-tripUpdatesExpiration).Unix() > lastUpdatedTripUpdates {
		log.Println("Updating trip update entries (GTFS-RT API)")
		tripUpdates, err := getTripUpdates()
		if err != nil {
			return []NextBus{}, err
		}
		cachedTripUpdates = tripUpdates
		lastUpdatedTripUpdates = currentLocalTime.Unix()
	}

	for _, tripUpdate := range cachedTripUpdates {
		tripId := tripUpdate.Trip.TripId
		timestamp := tripUpdate.Timestamp
		if tripId == nil || timestamp == nil {
			continue
		}
		nextBusEntry, ok := nextBusesMap[*tripId]
		if !ok {
			continue
		}
		for _, stopTimeUpdate := range tripUpdate.StopTimeUpdate {
			if stopTimeUpdate.StopId == nil {
				continue
			}
			// TODO: still not sure if calculating with delay is more
			// accurate than using the reported time.
			if *stopTimeUpdate.StopId == nextBusEntry.DepartureStopID && *timestamp > nextBusEntry.DepartureLastUpdateUnix {
				if stopTimeUpdate.Departure == nil {
					continue
				}
				if stopTimeUpdate.Departure.Delay != nil {
					nextBusEntry.DepartureTimeUnix = nextBusEntry.DepartureScheduledTimeUnix + int64(*stopTimeUpdate.Departure.Delay)
					nextBusEntry.DepartureLastUpdateUnix = *tripUpdate.Timestamp
				} else if stopTimeUpdate.Departure.Time != nil {
					nextBusEntry.DepartureTimeUnix = *stopTimeUpdate.Departure.Time
					nextBusEntry.DepartureLastUpdateUnix = *tripUpdate.Timestamp
				}
			}
			if *stopTimeUpdate.StopId == nextBusEntry.ArrivalStopID && *timestamp > nextBusEntry.ArrivalLastUpdateUnix {
				var arrival *gtfs.TripUpdate_StopTimeEvent
				if stopTimeUpdate.Arrival != nil {
					arrival = stopTimeUpdate.Arrival
				} else {
					arrival = stopTimeUpdate.Departure
				}
				if arrival == nil {
					continue
				}
				if arrival.Delay != nil {
					nextBusEntry.ArrivalTimeUnix = nextBusEntry.ArrivalScheduledTimeUnix + int64(*arrival.Delay)
					nextBusEntry.ArrivalLastUpdateUnix = *tripUpdate.Timestamp
				} else if arrival.Time != nil {
					nextBusEntry.ArrivalTimeUnix = *arrival.Time
					nextBusEntry.ArrivalLastUpdateUnix = *tripUpdate.Timestamp
				}
			}
		}
		nextBusesMap[*tripId] = nextBusEntry
	}

	var nextBuses []NextBus
	for _, nextBus := range nextBusesMap {
		nextBuses = append(nextBuses, nextBus)
	}

	sort.Slice(nextBuses, func(i, j int) bool {
		return nextBuses[i].DepartureTimeUnix < nextBuses[j].DepartureTimeUnix
	})
	firstIndex := 0
	for i, nextBus := range nextBuses {
		departureTime := time.Unix(nextBus.DepartureTimeUnix, 0)
		minimumOffset := time.Duration(minimumTimeLeftMinutes) * time.Minute
		if departureTime.After(currentLocalTime.Add(minimumOffset)) {
			firstIndex = i
			break
		}
	}
	lastIndex := min(len(nextBuses), firstIndex+numBuses)

	return nextBuses[firstIndex:lastIndex], nil
}
