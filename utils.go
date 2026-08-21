package main

import (
	"archive/zip"
	"encoding/csv"
	"encoding/json"
	"io"
	"iter"
	"net/http"
	"os"
	"path/filepath"
	"strings"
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

func downloadAndExtractZip(url, destDir string) error {
	var tmpZipFile, err = os.CreateTemp("", "tmp.zip")
	if err != nil {
		return err
	}
	defer os.Remove(tmpZipFile.Name())
	defer tmpZipFile.Close()

	{
		resp, err := http.Get(url)
		if err != nil {
			return err
		}
		defer resp.Body.Close()
		io.Copy(tmpZipFile, resp.Body)
	}
	return unzip(tmpZipFile.Name(), destDir)
}

func unzip(srcZip, destDir string) error {
	zipReader, err := zip.OpenReader(srcZip)
	if err != nil {
		return err
	}
	defer zipReader.Close()
	for _, srcFile := range zipReader.File {
		cleanSrcFilePath := filepath.Clean(srcFile.Name)
		if strings.HasPrefix(cleanSrcFilePath, "..") || strings.HasPrefix(cleanSrcFilePath, "/") {
			continue
		}
		outFilePath := filepath.Join(destDir, cleanSrcFilePath)
		if srcFile.FileInfo().IsDir() {
			os.MkdirAll(outFilePath, srcFile.Mode())
			continue
		}
		os.MkdirAll(filepath.Dir(outFilePath), 0755)

		outFileHandle, err := os.OpenFile(outFilePath, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, srcFile.Mode())
		if err != nil {
			return err
		}
		defer outFileHandle.Close()
		srcFileHandle, err := srcFile.Open()
		if err != nil {
			return err
		}
		defer srcFileHandle.Close()
		io.Copy(outFileHandle, srcFileHandle)
	}
	return nil
}

func iterateCsvFileRows(fileHandle *os.File) iter.Seq2[[]string, error] {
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
	RouteID   *string
	ServiceID *string
	TripID    *string
}

func tripsTxtLineFromRecords(records []string) TripsTxtLine {
	return TripsTxtLine{
		RouteID:   &records[0],
		ServiceID: &records[1],
		TripID:    &records[2],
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
