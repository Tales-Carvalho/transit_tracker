package main

import (
	"archive/zip"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"io"
	"log"
	"math"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/MobilityData/gtfs-realtime-bindings/golang/gtfs"
	"github.com/Tales-Carvalho/transit_tracker/minecraftiafont"
	"golang.org/x/image/bmp"
	"google.golang.org/protobuf/proto"
)

const (
	configFilepath               = "config.json"
	dataDirFilepath              = "data"
	timetableCutoffTime          = "04:00:00"
	realtimeUpdatesTtl           = time.Duration(30) * time.Second
	temperatureTtl               = time.Duration(5) * time.Minute
	approximateTimeThreshold     = time.Duration(2) * time.Minute
	scheduledTripsBackupFilename = "scheduled_trips_backup.json"
	imageWidth                   = 128
	imageHeight                  = 32
)

var fontColor = color.RGBA{R: 255, G: 204, B: 0, A: 255}

type TrackerConfig struct {
	ServerPort                        int          `json:"server_port"`
	TimezoneLocation                  string       `json:"tz_location"`
	GtfsDbURI                         string       `json:"gtfs_db_uri"`
	GtfsRtEndpointURI                 string       `json:"gtfs_rt_uri"`
	WeatherEndpointURI                string       `json:"weather_uri"`
	DestinationName                   string       `json:"dest_name"`
	NumberOfTripsOnScreen             int          `json:"num_trips_on_screen"`
	MinimumTimeLeftMinutes            int          `json:"min_time_left_minutes"`
	WalkingTimeFromArrivalStopMinutes int          `json:"walk_time_from_arrival_minutes"`
	TripConfigs                       []TripConfig `json:"trips"`
}

func (tc *TrackerConfig) overrideFromQueryParams(urlValues url.Values) {
	if val := urlValues.Get("num_trips_on_screen"); val != "" {
		valInt, err := strconv.Atoi(val)
		if err == nil {
			tc.NumberOfTripsOnScreen = valInt
		}
	}
}

type TripConfig struct {
	RouteID         string `json:"route_id"`
	DirectionID     int    `json:"direction_id"`
	DepartureStopID string `json:"departure_stop_id"`
	ArrivalStopID   string `json:"arrival_stop_id"`
}

type Trip struct {
	TripID                     string
	ServiceID                  string
	RouteID                    string
	DirectionID                int
	DepartureStopID            string
	ArrivalStopID              string
	DepartureScheduledTimeUnix int64
	DepartureTimeUnix          int64
	DepartureLastUpdateUnix    uint64
	ArrivalScheduledTimeUnix   int64
	ArrivalTimeUnix            int64
	ArrivalLastUpdateUnix      uint64
}

type TrackerRowData struct {
	RouteID                     string
	DepartureTime               time.Time
	TimeLeftForDeparture        time.Duration
	ArrivalTime                 time.Time
	IsApproximate               bool
	DepartureTimeScheduleOffset time.Duration
}

type TripsMap map[string]*Trip
type TripUpdatesSlice []*gtfs.TripUpdate

// TODO: transform this into AppContext, add time location and config
type AppContext struct {
	Config         *TrackerConfig
	TimeLocation   *time.Location
	ScheduledTrips Cached[TripsMap]
	TripUpdates    Cached[TripUpdatesSlice]
	Temperature    Cached[float64]
}

func main() {
	config, err := loadConfig(configFilepath)
	if err != nil {
		log.Fatalf("Error while loading config: %v", err)
	}
	timeLocation, err := time.LoadLocation(config.TimezoneLocation)
	if err != nil {
		log.Fatalf("Error loading timezone: %v", err)
	}
	mux := http.NewServeMux()

	mux.Handle("/", http.FileServer(http.Dir("./static")))

	appContext := AppContext{
		Config:       config,
		TimeLocation: timeLocation,
	}

	mux.HandleFunc("/tracker_text", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			return
		}
		config.overrideFromQueryParams(r.URL.Query())
		text, err := getTrackerText(&appContext)
		if err != nil {
			log.Println(err.Error())
			w.WriteHeader(http.StatusInternalServerError)
			w.Write([]byte(err.Error()))
			return
		}
		w.Header().Add("Content-Type", "text/plain; charset=utf-8")
		w.WriteHeader(http.StatusOK)
		fmt.Fprint(w, text)
	})

	mux.HandleFunc("/tracker_image", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			return
		}
		config.overrideFromQueryParams(r.URL.Query())
		text, err := getTrackerText(&appContext)
		if err != nil {
			log.Println(err.Error())
			w.WriteHeader(http.StatusInternalServerError)
			w.Write([]byte(err.Error()))
			return
		}
		img := image.NewRGBA(image.Rect(0, 0, imageWidth, imageHeight))
		draw.Draw(img, img.Bounds(), &image.Uniform{C: color.Black}, image.Point{X: 0, Y: 0}, draw.Src)
		for i, line := range strings.Split(text, "\n") {
			minecraftiafont.Font.DrawString(img, 0, i*minecraftiafont.Font.GetHeight(), line, fontColor)
		}
		w.Header().Add("Content-Type", "image/bmp")
		if err = bmp.Encode(w, img); err != nil {
			log.Println(err)
		}
	})

	log.Println("Server open in port", config.ServerPort)
	http.ListenAndServe(":"+strconv.Itoa(config.ServerPort), mux)
}

func loadConfig(configFilepath string) (*TrackerConfig, error) {
	var config *TrackerConfig = nil
	configFile, err := os.Open(configFilepath)
	if err != nil {
		return config, err
	}
	defer configFile.Close()
	jsonDecoder := json.NewDecoder(configFile)
	if err := jsonDecoder.Decode(&config); err != nil {
		return config, err
	}
	return config, nil
}

func getTrackerText(ctx *AppContext) (string, error) {
	// TODO: getting scheduled trips and getting trip updates are parallelizable
	tripsMap, err := getScheduledTrips(ctx.Config.GtfsDbURI, ctx.Config.TripConfigs, ctx.TimeLocation, &ctx.ScheduledTrips)
	if err != nil {
		return "", err
	}
	tripUpdates, err := getTripUpdates(ctx.Config.GtfsRtEndpointURI, ctx.Config.TripConfigs, &ctx.TripUpdates)
	if err != nil {
		return "", err
	}
	temperature, err := getCurrentTemperature(ctx.Config.WeatherEndpointURI, &ctx.Temperature)
	if err != nil {
		return "", err
	}
	applyTripUpdates(tripsMap, tripUpdates)
	tripsOnScreen := filterTrips(tripsMap, ctx.Config.MinimumTimeLeftMinutes, ctx.Config.NumberOfTripsOnScreen)

	trackerRows := make([]TrackerRowData, len(tripsOnScreen))
	currentLocalTime := time.Now()
	for i, trip := range tripsOnScreen {
		departureTime := time.Unix(trip.DepartureTimeUnix, 0)
		trackerRows[i] = TrackerRowData{
			RouteID:                     trip.RouteID,
			DepartureTime:               departureTime,
			TimeLeftForDeparture:        departureTime.Sub(currentLocalTime),
			ArrivalTime:                 time.Unix(trip.ArrivalTimeUnix, 0).Add(time.Duration(ctx.Config.WalkingTimeFromArrivalStopMinutes) * time.Minute),
			IsApproximate:               currentLocalTime.Sub(time.Unix(int64(trip.DepartureLastUpdateUnix), 0)) > approximateTimeThreshold,
			DepartureTimeScheduleOffset: departureTime.Sub(time.Unix(trip.DepartureScheduledTimeUnix, 0)),
		}
	}
	var trackerTextBuilder strings.Builder
	trackerTextBuilder.WriteString(formatTrackerTitle(*temperature, ctx.TimeLocation))
	trackerTextBuilder.WriteRune('\n')
	trackerTextBuilder.WriteString(formatTrackerHeader(ctx.Config.DestinationName))
	trackerTextBuilder.WriteRune('\n')
	for i, trackerRowData := range trackerRows {
		trackerTextBuilder.WriteString(formatTrackerRow(trackerRowData, ctx.TimeLocation))
		if i < len(trackerRows)-1 {
			trackerTextBuilder.WriteRune('\n')
		}
	}
	return trackerTextBuilder.String(), nil
}

func filterTrips(tripsMap *TripsMap, minimumTimeLeftMinutes int, numberOfTrips int) []*Trip {
	var trips []*Trip
	for _, trip := range *tripsMap {
		if trip.ArrivalTimeUnix == 0 || trip.DepartureTimeUnix == 0 {
			continue
		}
		trips = append(trips, trip)
	}

	sort.Slice(trips, func(i, j int) bool {
		return trips[i].DepartureTimeUnix < trips[j].DepartureTimeUnix
	})
	firstIndex := 0
	currentLocalTime := time.Now()
	minimumOffset := time.Duration(minimumTimeLeftMinutes) * time.Minute
	minimumDepartureTime := currentLocalTime.Add(minimumOffset)
	for i, nextTrip := range trips {
		departureTime := time.Unix(nextTrip.DepartureTimeUnix, 0)
		if departureTime.After(minimumDepartureTime) {
			firstIndex = i
			break
		}
	}
	lastIndex := min(len(trips), firstIndex+numberOfTrips)
	return trips[firstIndex:lastIndex]
}

func formatTrackerTitle(currentTemperature float64, location *time.Location) string {
	return fmt.Sprintf("    %s  %3.1f°C    ",
		time.Now().In(location).Format("15:04"),
		currentTemperature,
	)
}

func formatTrackerHeader(destination string) string {
	return fmt.Sprintf("bus   departure @%-4s", destination)
}

func formatTrackerRow(trackerRowData TrackerRowData, location *time.Location) string {
	var approximateSymbol string = " "
	if trackerRowData.IsApproximate {
		approximateSymbol = "~"
	} else if trackerRowData.TimeLeftForDeparture.Minutes() > 99 {
		approximateSymbol = "+"
	}
	// var statusText string = "O T"
	// depTimeOffsetMinutes := math.Round(trackerRowData.DepartureTimeScheduleOffset.Minutes())
	// if depTimeOffsetMinutes > 1 {
	// 	statusText = fmt.Sprintf("L %.0fm", depTimeOffsetMinutes)
	// } else if depTimeOffsetMinutes < -1 {
	// 	statusText = fmt.Sprintf("E %.0fm", -depTimeOffsetMinutes)
	// }
	return fmt.Sprintf("%-4s %s%2.0fm-%s %s",
		trackerRowData.RouteID,
		approximateSymbol,
		math.Min(math.Round(trackerRowData.TimeLeftForDeparture.Minutes()), 99),
		trackerRowData.DepartureTime.In(location).Format("15:04"),
		trackerRowData.ArrivalTime.In(location).Format("15:04"),
	)
}

func getScheduledTrips(dbUri string, tripConfigs []TripConfig, timeLocation *time.Location, cacheHandle *Cached[TripsMap]) (*TripsMap, error) {
	cacheHandle.Lock()
	defer cacheHandle.Unlock()
	if trips := cacheHandle.Get(); trips != nil {
		return trips, nil
	}
	jsonBackupFilepath := filepath.Join(dataDirFilepath, scheduledTripsBackupFilename)
	backedUpScheduledTrips, _ := tryLoadJsonBackup[Cached[TripsMap]](jsonBackupFilepath)
	if backedUpScheduledTrips != nil {
		log.Println("Loaded JSON back up for scheduled trips")
		cacheHandle.Value = backedUpScheduledTrips.Value
		cacheHandle.Expiration = backedUpScheduledTrips.Expiration
		if trips := cacheHandle.Get(); trips != nil {
			return trips, nil
		}
		log.Println("JSON back up is out of date, calculating scheduled trips")
	}
	cutoffTimeDuration, err := parseGTFSTimeDuration(timetableCutoffTime)
	if err != nil {
		return nil, err
	}
	currentLocalTime := time.Now().In(timeLocation)
	offsetTime := currentLocalTime.Add(-cutoffTimeDuration)
	today := time.Date(offsetTime.Year(), offsetTime.Month(), offsetTime.Day(), 0, 0, 0, 0, offsetTime.Location())
	tomorrow := today.Add(time.Duration(24) * time.Hour)
	tripsMap, err := calculateScheduledTrips(dbUri, tripConfigs, today)
	if err != nil {
		return nil, err
	}
	cacheHandle.Update(tripsMap, tomorrow.Add(cutoffTimeDuration))
	trySaveJsonBackup(filepath.Join(dataDirFilepath, scheduledTripsBackupFilename), &cacheHandle)
	if tripsMap != nil {
		return tripsMap, nil
	}
	return nil, nil
}

func calculateScheduledTrips(dbUri string, tripConfigs []TripConfig, today time.Time) (*TripsMap, error) {
	date := today.Format("20060102")
	// 0: download zip file from dbUri
	tmpZipFile, err := os.CreateTemp("", "tmp.zip")
	if err != nil {
		return nil, err
	}
	defer os.Remove(tmpZipFile.Name())
	defer tmpZipFile.Close()
	{
		resp, err := http.Get(dbUri)
		if err != nil {
			return nil, err
		}
		defer resp.Body.Close()
		io.Copy(tmpZipFile, resp.Body)
	}
	zipReader, err := zip.OpenReader(tmpZipFile.Name())
	if err != nil {
		return nil, err
	}
	defer zipReader.Close()
	// 1: from calender_dates.txt, get service_id that matches datestamp
	serviceIdsSet := make(Set[string])
	log.Println("Processing calendar_dates.txt")
	{
		zippedCalendarDatesFile := findNamedFileInZip("calendar_dates.txt", zipReader)
		calendarDatesFile, err := zippedCalendarDatesFile.Open()
		if err != nil {
			return nil, err
		}
		defer calendarDatesFile.Close()
		for records, err := range iterateCsvFileRows(calendarDatesFile) {
			if err != nil {
				return nil, err
			}
			line := calendarDatesTxtLineFromRecords(records)
			if *line.Date == date {
				serviceIdsSet.Add(*line.ServiceID)
			}
		}
		if len(serviceIdsSet) == 0 {
			return nil, errors.New("No ServiceID found in calendar_dates.txt")
		}
	}
	// 2: from trips.txt, get list of trip_ids that match route_ids and service_id
	tripsMap := make(TripsMap)
	log.Println("Processing trips.txt")
	{
		zippedTripsFile := findNamedFileInZip("trips.txt", zipReader)
		tripsFile, err := zippedTripsFile.Open()
		if err != nil {
			return nil, err
		}
		for records, err := range iterateCsvFileRows(tripsFile) {
			if err != nil {
				return nil, err
			}
			line := tripsTxtLineFromRecords(records)
			if !serviceIdsSet.Has(*line.ServiceID) {
				continue
			}
			lineDirIdInt, err := strconv.Atoi(*line.DirectionID)
			if err != nil {
				return nil, err
			}
			for _, tripConfig := range tripConfigs {
				if tripConfig.RouteID == *line.RouteID && tripConfig.DirectionID == lineDirIdInt {
					tripsMap[*line.TripID] = &Trip{
						TripID:          *line.TripID,
						RouteID:         *line.RouteID,
						ServiceID:       *line.ServiceID,
						DirectionID:     lineDirIdInt,
						DepartureStopID: tripConfig.DepartureStopID,
						ArrivalStopID:   tripConfig.ArrivalStopID,
					}
					break
				}
			}
		}
	}
	// 3: from stop_times.txt, for each trip_id get arrival_time matching arrival_stop_id and departure_time matching departure_stop_id
	log.Println("Processing stop_times.txt")
	{
		zippedStopTimesFile := findNamedFileInZip("stop_times.txt", zipReader)
		stopTimesFile, err := zippedStopTimesFile.Open()
		if err != nil {
			return nil, err
		}
		for records, err := range iterateCsvFileRows(stopTimesFile) {
			if err != nil {
				return nil, err
			}
			line := stopTimesTxtLineFromRecords(records)
			trip, exists := tripsMap[*line.TripID]
			if exists {
				if *line.StopID == trip.DepartureStopID {
					departureTimeDuration, err := parseGTFSTimeDuration(*line.DepartureTime)
					if err != nil {
						return nil, err
					}
					trip.DepartureTimeUnix = today.Add(departureTimeDuration).Unix()
					trip.DepartureScheduledTimeUnix = trip.DepartureTimeUnix
				}
				if *line.StopID == trip.ArrivalStopID {
					arrivalTimeDuration, err := parseGTFSTimeDuration(*line.ArrivalTime)
					if err != nil {
						return nil, err
					}
					trip.ArrivalTimeUnix = today.Add(arrivalTimeDuration).Unix()
					trip.ArrivalScheduledTimeUnix = trip.ArrivalTimeUnix
				}
			}
		}
	}
	return &tripsMap, nil
}

func applyTripUpdates(trips *TripsMap, tripUpdates *TripUpdatesSlice) {
	for _, tripUpdate := range *tripUpdates {
		tripId := tripUpdate.Trip.TripId
		if tripId == nil || tripUpdate.Timestamp == nil {
			continue
		}
		tripEntry, ok := (*trips)[*tripId]
		if !ok {
			continue
		}
		applyTripUpdate(tripEntry, tripUpdate)
	}
}

func getTripUpdates(gtfsRtUrl string, tripConfigs []TripConfig, cacheHandle *Cached[TripUpdatesSlice]) (*TripUpdatesSlice, error) {
	cacheHandle.Lock()
	defer cacheHandle.Unlock()

	if recentTripUpdates := cacheHandle.Get(); recentTripUpdates != nil {
		return recentTripUpdates, nil
	}

	log.Println("Updating trip update entries (GTFS-RT API)")

	feed := gtfs.FeedMessage{}
	{
		client := &http.Client{}
		req, err := http.NewRequest("GET", gtfsRtUrl, nil)
		if err != nil {
			return nil, err
		}
		// req.SetBasicAuth(username, password)
		resp, err := client.Do(req)
		if err != nil {
			return nil, err
		}
		defer resp.Body.Close()

		body, err := io.ReadAll(resp.Body)
		if err != nil {
			return nil, err
		}

		err = proto.Unmarshal(body, &feed)
		if err != nil {
			return nil, err
		}
	}

	var tripUpdates TripUpdatesSlice
	for _, entity := range feed.Entity {
		tripUpdate := entity.GetTripUpdate()
		if tripUpdate != nil {
			for _, tripConfig := range tripConfigs {
				if tripUpdate.Trip.GetRouteId() == tripConfig.RouteID && tripUpdate.Trip.GetDirectionId() == uint32(tripConfig.DirectionID) {
					tripUpdates = append(tripUpdates, tripUpdate)
					break
				}
			}
		}
	}
	cacheHandle.Update(&tripUpdates, time.Now().Add(realtimeUpdatesTtl))
	return &tripUpdates, nil
}

func applyTripUpdate(trip *Trip, tripUpdate *gtfs.TripUpdate) {
	for _, stopTimeUpdate := range tripUpdate.StopTimeUpdate {
		if stopTimeUpdate.StopId == nil {
			continue
		}
		// TODO: still not sure if calculating with delay is more
		// accurate than using the reported time.
		// Might try calculating both and logging if they differ for any
		// reason
		if *stopTimeUpdate.StopId == trip.DepartureStopID && *tripUpdate.Timestamp > trip.DepartureLastUpdateUnix {
			if stopTimeUpdate.Departure == nil {
				continue
			}
			if stopTimeUpdate.Departure.Delay != nil {
				trip.DepartureTimeUnix = trip.DepartureScheduledTimeUnix + int64(*stopTimeUpdate.Departure.Delay)
				trip.DepartureLastUpdateUnix = *tripUpdate.Timestamp
			} else if stopTimeUpdate.Departure.Time != nil {
				trip.DepartureTimeUnix = *stopTimeUpdate.Departure.Time
				trip.DepartureLastUpdateUnix = *tripUpdate.Timestamp
			}
		}
		if *stopTimeUpdate.StopId == trip.ArrivalStopID && *tripUpdate.Timestamp > trip.ArrivalLastUpdateUnix {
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
				trip.ArrivalTimeUnix = trip.ArrivalScheduledTimeUnix + int64(*arrival.Delay)
				trip.ArrivalLastUpdateUnix = *tripUpdate.Timestamp
			} else if arrival.Time != nil {
				trip.ArrivalTimeUnix = *arrival.Time
				trip.ArrivalLastUpdateUnix = *tripUpdate.Timestamp
			}
		}
	}
}

type WeatherPayload struct {
	Features []struct {
		Properties struct {
			CurrentConditions struct {
				Temperature struct {
					Value struct {
						En float64 `json:"en"`
					} `json:"value"`
				} `json:"temperature"`
			} `json:"currentConditions"`
		} `json:"properties"`
	} `json:"features"`
}

func getCurrentTemperature(weatherUrl string, cacheHandle *Cached[float64]) (*float64, error) {
	cacheHandle.Lock()
	defer cacheHandle.Unlock()

	if currentTemperature := cacheHandle.Get(); currentTemperature != nil {
		return currentTemperature, nil
	}
	log.Println("Updating current temperature (Weather.gc.ca API)")
	var currentTemperature float64
	{
		client := &http.Client{}
		req, err := http.NewRequest("GET", weatherUrl, nil)
		if err != nil {
			return nil, err
		}
		resp, err := client.Do(req)
		if err != nil {
			return nil, err
		}
		defer resp.Body.Close()

		var data WeatherPayload
		err = json.NewDecoder(resp.Body).Decode(&data)
		if err != nil {
			return nil, err
		}

		currentTemperature = data.Features[0].Properties.CurrentConditions.Temperature.Value.En
	}
	cacheHandle.Update(&currentTemperature, time.Now().Add(temperatureTtl))
	return &currentTemperature, nil
}
