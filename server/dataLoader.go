package main

import (
	"archive/zip"
	"encoding/csv"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"time"

	"gopkg.in/yaml.v2"
)

var filePaths []string

func loadCandleFiles() {

	startDateYear, startDateMonth := getYearMonthFromDate(cfg.StartMonth)
	endDateYear, endDateMonth := getYearMonthFromDate(cfg.EndMonth)
	if startDateYear > endDateYear || (startDateYear == endDateYear && startDateMonth > endDateMonth) {
		panic("Start date must be before end date")
	}
	createDirectoryIfNotExists(cfg.Symbol)
	csvNames, err := getCSVFileNames(cfg.Symbol) // Getting list of CSV files in directory
	if err != nil {
		panic("Cannot get CSV file names: " + err.Error())
	}

	//Crating directory for saving data
	for year := startDateYear; year <= endDateYear; year++ {
		month := startDateMonth
		if year == startDateYear {
			month = startDateMonth
		} else {
			month = 1
		}
		for ; month <= 12; month++ {
			if year == endDateYear && month > endDateMonth {
				break
			}
			filename := fmt.Sprintf("%s-%s-%d-%02d.zip", cfg.Symbol, cfg.Interval, year, month)
			filenameCSV := fmt.Sprintf("%s-%s-%d-%02d.csv", cfg.Symbol, cfg.Interval, year, month)

			// Checking if CSV file exists
			csvExists := false
			for _, csvName := range csvNames {
				if filepath.Base(csvName) == filenameCSV {
					csvExists = true
					log.Println("File already exists:", csvName)
					filePaths = append(filePaths, csvName) // Adding existing CSV file to the list
					break
				}
			}
			if csvExists {
				continue // Skip downloading if CSV exists
			}
			url := fmt.Sprintf("https://data.binance.vision/data/futures/um/monthly/klines/%s/%s/%s", cfg.Symbol, cfg.Interval, filename)

			log.Println("Download:", url)
			resp, err := http.Get(url)
			if err != nil {
				log.Panic(err)
			}
			defer resp.Body.Close()

			// Saving ZIP to temp file
			tmpZipFile := "tmp.zip"
			out, err := os.Create(tmpZipFile)
			if err != nil {
				log.Panic(err)
			}
			_, err = io.Copy(out, resp.Body)
			if err != nil {
				log.Panic(err)
			}
			out.Close()

			// Unzipping ZIP
			r, err := zip.OpenReader(tmpZipFile)
			if err != nil {
				log.Panic(err)
			}
			defer r.Close()

			for _, f := range r.File {
				log.Println("Unzip file:", f.Name)
				rc, err := f.Open()
				if err != nil {
					log.Panic(err)
				}
				defer rc.Close()

				outFile, err := os.Create("./" + cfg.Symbol + "/" + f.Name)
				if err != nil {
					log.Panic(err)
				}
				defer outFile.Close()

				_, err = io.Copy(outFile, rc)
				if err != nil {
					log.Panic(err)
				}
				filePaths = append(filePaths, outFile.Name()) // Adding unzipped CSV file to the list
			}

			// Deleting temp ZIP
			os.Remove(tmpZipFile)
			log.Print("Ready!")
		}
	}

}

func getYearMonthFromDate(date string) (int, int) {
	year, err := strconv.Atoi(date[0:4])
	if err != nil {
		log.Panic("Invalid date format for year")
	}
	month, err := strconv.Atoi(date[5:7])
	if err != nil {
		log.Panic("Invalid date format for month")
	}

	return year, month
}

func createDirectoryIfNotExists(symbol string) {
	if _, err := os.Stat(symbol); os.IsNotExist(err) {
		err := os.MkdirAll(symbol, 0755)
		if err != nil {
			log.Panic("Cannot create directory: " + err.Error())
		}
		log.Println("Created directory:", symbol)
	} else {
		log.Println("Directory exists:", symbol)
	}
}

func getCSVFileNames(symbol string) ([]string, error) {
	matches, err := filepath.Glob("./" + symbol + "/*.csv")
	if err != nil {
		return nil, err
	}
	return matches, nil
}

func LoadConfig(path string) Config {
	var cfg Config

	data, err := os.ReadFile(path)
	if err != nil {
		panic("Cannot read config file: " + err.Error())
	}

	err = yaml.Unmarshal(data, &cfg)
	if err != nil {
		panic("Cannot parse config file: " + err.Error())
	}

	return cfg
}

func LoadCandlesFromCSV(path string, sep rune) ([]Candle, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, err

	}
	defer file.Close()

	reader := csv.NewReader(file)
	reader.Comma = sep // Set separator
	records, err := reader.ReadAll()
	if err != nil {
		return nil, err
	}

	var candles []Candle
	for i, r := range records {
		if i == 0 {
			continue // skip header
		}
		if len(r) < 6 {
			return nil, fmt.Errorf("row %d has insufficient columns", i)
		}
		var t time.Time
		switch len(r[0]) {
		case 13:
			ms, _ := strconv.ParseInt(r[0], 10, 64)
			t = time.Unix(0, ms*int64(time.Millisecond))
		case 16:
			us, _ := strconv.ParseInt(r[0], 10, 64)
			t = time.Unix(0, us*int64(time.Microsecond))
		default:
			// handle error
		}

		open, _ := strconv.ParseFloat(r[1], 64)
		high, _ := strconv.ParseFloat(r[2], 64)
		low, _ := strconv.ParseFloat(r[3], 64)
		closeVal, _ := strconv.ParseFloat(r[4], 64)
		volume, _ := strconv.ParseFloat(r[5], 64)
		// log.Printf("Loaded candle: %s Open: %.2f High: %.2f Low: %.2f Close: %.2f", t, open, high, low, closeVal)
		candles = append(candles, Candle{
			Timestamp: t,
			Open:      open,
			High:      high,
			Low:       low,
			Close:     closeVal,
			Volume:    volume,
		})
	}
	return candles, nil
}
