package main

import (
	"regexp"
	"strconv"
	"strings"
	"time"
)

const isoClock = `(?:\d{2}(?::\d{2}){2}|\d{6})(?:[.,]\d+)?|\d{2}:\d{2}|\d{4}|\d{2}`

// The Python reference uses datetime.fromisoformat. Go's RFC3339 parser
// accepts some invalid offsets and omits valid basic dates and short offsets.
var isoCaptureDate = regexp.MustCompile(
	`^(\d{4}-\d{2}-\d{2}|\d{8}|\d{4}-W\d{2}(?:-\d)?|\d{4}W\d{2}\d?)(?s:.)(` +
		isoClock + `)(?:Z|([+-])(` + isoClock + `))$`)

func captureDate(raw string, now time.Time) (time.Time, error) {
	parts := isoCaptureDate.FindStringSubmatch(raw)
	if parts == nil {
		return time.Time{}, refusal("capture date must be an offset-aware timestamp")
	}
	day, validDay := captureCalendarDate(parts[1])
	clock, validClock := captureClock(parts[2], false)
	offset, validOffset := captureClock(parts[4], true)
	if !validDay || !validClock || !validOffset {
		return time.Time{}, refusal("capture date must be an offset-aware timestamp")
	}
	if parts[3] == "-" {
		offset = -offset
	}
	observed := day.Add(clock - offset)
	if observed.After(now.Truncate(time.Microsecond)) {
		return time.Time{}, refusal("capture date must be offset-aware and cannot be in the future")
	}
	return observed, nil
}

func captureCalendarDate(raw string) (time.Time, bool) {
	date := strings.ReplaceAll(raw, "-", "")
	year := captureDecimal(date[:4])
	if year == 0 {
		return time.Time{}, false
	}
	if date[4] != 'W' {
		day, err := time.Parse("20060102", date)
		return day, err == nil
	}

	week := captureDecimal(date[5:7])
	weekday := 1
	if len(date) == 8 {
		weekday = captureDecimal(date[7:])
	}
	if weekday < 1 || weekday > 7 || week < 1 || week > 53 {
		return time.Time{}, false
	}
	// January 4 belongs to ISO week 1. Its weekday gives the preceding Monday.
	jan4 := time.Date(year, time.January, 4, 0, 0, 0, 0, time.UTC)
	mondayOffset := (int(jan4.Weekday()) + 6) % 7
	day := jan4.AddDate(0, 0, (week-1)*7+weekday-1-mondayOffset)
	isoYear, isoWeek := day.ISOWeek()
	return day, isoYear == year && isoWeek == week && day.Year() <= 9999
}

func captureClock(raw string, offset bool) (time.Duration, bool) {
	if raw == "" {
		return 0, true // Z
	}
	digits, fraction, _ := strings.Cut(strings.ReplaceAll(raw, ",", "."), ".")
	digits = strings.ReplaceAll(digits, ":", "")
	padded := digits + "0000"
	hour := captureDecimal(padded[:2])
	minute := captureDecimal(padded[2:4])
	second := captureDecimal(padded[4:6])
	micros := captureDecimal((fraction[:min(len(fraction), 6)] + "000000")[:6])
	value := time.Duration(hour)*time.Hour + time.Duration(minute)*time.Minute +
		time.Duration(second)*time.Second + time.Duration(micros)*time.Microsecond
	if offset {
		// Python normalizes the offset components before it checks the total.
		return value, value < 24*time.Hour
	}
	return value, hour < 24 && minute < 60 && second < 60
}

func captureDecimal(digits string) int {
	value, _ := strconv.Atoi(digits) // The timestamp grammar admits only ASCII digits here.
	return value
}
