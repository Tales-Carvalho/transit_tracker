package main

import (
	"archive/zip"
	"encoding/csv"
	"encoding/json"
	"io"
	"iter"
	"os"
	"sync"
	"time"
)

type Set[T comparable] map[T]struct{}

func (s *Set[T]) Add(value T) {
	(*s)[value] = struct{}{}
}

func (s *Set[T]) Has(value T) bool {
	_, exists := (*s)[value]
	return exists
}

func (s *Set[T]) Remove(value T) {
	delete(*s, value)
}

func (s *Set[T]) Clear() {
	*s = make(map[T]struct{})
}

type Cached[T any] struct {
	Value      *T
	Expiration int64
	Mutex      sync.RWMutex `json:"-"`
}

func (c *Cached[T]) Lock() {
	c.Mutex.Lock()
}

func (c *Cached[T]) Unlock() {
	c.Mutex.Unlock()
}

func (c *Cached[T]) Update(value *T, expiration time.Time) {
	c.Value = value
	c.Expiration = expiration.Unix()
}

func (c *Cached[T]) Get() *T {
	if c.Expiration == 0 || time.Now().Unix() > c.Expiration {
		return nil
	}
	return c.Value
}

func tryLoadJsonBackup[T any](backupFilepath string) (*T, error) {
	var value T
	jsonBackupFile, err := os.Open(backupFilepath)
	if err != nil {
		return nil, err
	}
	defer jsonBackupFile.Close()
	jsonDecoder := json.NewDecoder(jsonBackupFile)
	if err := jsonDecoder.Decode(&value); err != nil {
		return nil, err
	}
	return &value, nil
}

func trySaveJsonBackup[T any](backupFilepath string, data *T) error {
	jsonBackupFile, err := os.Create(backupFilepath)
	if err != nil {
		return err
	}
	defer jsonBackupFile.Close()
	jsonEncoder := json.NewEncoder(jsonBackupFile)
	if err := jsonEncoder.Encode(data); err != nil {
		return err
	}
	return nil
}

func parseGTFSTimeDuration(stringDuration string) (time.Duration, error) {
	convertedDuration := stringDuration[:2] + "h" + stringDuration[3:5] + "m" + stringDuration[6:] + "s"
	return time.ParseDuration(convertedDuration)
}

func findNamedFileInZip(filename string, zipReader *zip.ReadCloser) *zip.File {
	for _, srcFile := range zipReader.File {
		if srcFile.Name == filename {
			return srcFile
		}
	}
	return nil
}

func iterateCsvFileRows(fileHandle io.Reader) iter.Seq2[[]string, error] {
	return func(yield func([]string, error) bool) {
		csvReader := csv.NewReader(fileHandle)
		_, err := csvReader.Read() // header
		if err != nil {
			yield(nil, err)
			return
		}
		for {
			records, err := csvReader.Read()
			if err == io.EOF {
				return
			}
			if err != nil {
				yield(nil, err)
				return
			}
			if !yield(records, nil) {
				return
			}
		}
	}
}

type CalendarDatesTxtLine struct {
	ServiceID *string
	Date      *string
}

func calendarDatesTxtLineFromRecords(records []string) CalendarDatesTxtLine {
	return CalendarDatesTxtLine{
		ServiceID: &records[0],
		Date:      &records[1],
	}
}

type TripsTxtLine struct {
	RouteID     *string
	ServiceID   *string
	TripID      *string
	DirectionID *string
}

func tripsTxtLineFromRecords(records []string) TripsTxtLine {
	return TripsTxtLine{
		RouteID:     &records[0],
		ServiceID:   &records[1],
		TripID:      &records[2],
		DirectionID: &records[4],
	}
}

type StopTimesTxtLine struct {
	TripID        *string
	ArrivalTime   *string
	DepartureTime *string
	StopID        *string
}

func stopTimesTxtLineFromRecords(records []string) StopTimesTxtLine {
	return StopTimesTxtLine{
		TripID:        &records[0],
		ArrivalTime:   &records[1],
		DepartureTime: &records[2],
		StopID:        &records[3],
	}
}
