package main

import (
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

const isoClock = `(?:\d{2}(?::\d{2}){2}|\d{6})(?:[.,]\d+)?|\d{2}:\d{2}|\d{4}|\d{2}`

// The Python reference uses datetime.fromisoformat. Go's RFC3339 parser
// accepts some invalid offsets and omits valid basic dates and short offsets.
var (
	isoCaptureDay  = regexp.MustCompile(`^\d{4}(?:-\d{2}-\d{2}|\d{4}|-W\d{2}(?:-\d)?|W\d{2}\d?)$`)
	isoCaptureTime = regexp.MustCompile(`^(` + isoClock + `)(?:Z|([+-])(` + isoClock + `))$`)
)

func captureDate(raw string, now time.Time) (time.Time, error) {
	if len(raw) < 11 {
		return time.Time{}, refusal("capture date must be an offset-aware timestamp")
	}
	end := captureDateEnd(raw)
	if !isoCaptureDay.MatchString(raw[:end]) {
		return time.Time{}, refusal("capture date must be an offset-aware timestamp")
	}
	_, separatorWidth := utf8.DecodeRuneInString(raw[end:])
	parts := isoCaptureTime.FindStringSubmatch(raw[end+separatorWidth:])
	if parts == nil {
		return time.Time{}, refusal("capture date must be an offset-aware timestamp")
	}
	day, validDay := captureCalendarDate(raw[:end])
	clock, validClock := captureClock(parts[1], false)
	offset, validOffset := captureClock(parts[3], true)
	if !validDay || !validClock || !validOffset {
		return time.Time{}, refusal("capture date must be an offset-aware timestamp")
	}
	local := day.Add(clock)
	if local.Year() > 9999 {
		return time.Time{}, refusal("capture date must be an offset-aware timestamp")
	}
	if parts[2] == "-" {
		offset = -offset
	}
	observed := local.Add(-offset)
	if observed.After(now.Truncate(time.Microsecond)) {
		return time.Time{}, refusal("capture date must be offset-aware and cannot be in the future")
	}
	return observed, nil
}

// Pick the date boundary before parsing the clock. In a basic week date, an
// optional weekday and a digit separator compete for the same position.
func captureDateEnd(raw string) int {
	switch {
	case raw[4] == '-' && raw[5] != 'W':
		return 10
	case raw[4] == '-':
		if raw[8] == '-' && !captureDigit(raw[10]) {
			return 10
		}
	case raw[4] == 'W':
		next := 7
		for next < len(raw) && captureDigit(raw[next]) {
			next++
		}
		if next == 7 || next > 8 && next%2 == 0 {
			return 7
		}
	}
	return 8
}

func captureDigit(value byte) bool {
	return value >= '0' && value <= '9'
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
	if value == 24*time.Hour && hour == 24 {
		return value, true // ISO end of day denotes midnight on the next date.
	}
	return value, hour < 24 && minute < 60 && second < 60
}

func captureDecimal(digits string) int {
	value, _ := strconv.Atoi(digits) // The timestamp grammar admits only ASCII digits here.
	return value
}
