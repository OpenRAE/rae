package verification

import (
	"bytes"
	"encoding/json"
	"encoding/json/jsontext"
	jsonv2 "encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/OpenRAE/rae/implementations/tooling/go/governance"
)

var errInvalidJSON = errors.New("cohort payload on stdin is not valid JSON")
var isoWeekDate = regexp.MustCompile(`^([0-9]{4})(-?)W([0-9]{2})(-?[1-7])?`)
var isoDateTimeSeparator = regexp.MustCompile(`(?s)^([0-9]{4}-[0-9]{2}-[0-9]{2}|[0-9]{8}).`)
var isoUTCOffset = regexp.MustCompile(`^[+-](?:[0-9]{2}|[0-9]{2}:?[0-9]{2}|[0-9]{6}(?:[.,][0-9]+)?|[0-9]{2}:[0-9]{2}:[0-9]{2}(?:[.,][0-9]+)?)$`)

type timingStatistics struct {
	Count  int      `json:"count"`
	Median *float64 `json:"median"`
	P95    *float64 `json:"p95"`
}

type latencySummary struct {
	Execution     timingStatistics `json:"execution_seconds"`
	FinalRequired timingStatistics `json:"final_required_completion_seconds"`
	Queue         timingStatistics `json:"queue_seconds"`
	RerunAttempts int              `json:"rerun_attempts"`
	Runs          int              `json:"runs"`
	FirstFailure  timingStatistics `json:"time_to_first_failure_seconds"`
}

type latencySamples struct {
	runs, reruns                        int
	queue, execution, failure, required []float64
}

func (s *latencySamples) summary() latencySummary {
	return latencySummary{
		Runs: s.runs, RerunAttempts: s.reruns, Queue: statistics(s.queue), Execution: statistics(s.execution),
		FirstFailure: statistics(s.failure), FinalRequired: statistics(s.required),
	}
}

func statistics(values []float64) timingStatistics {
	if len(values) == 0 {
		return timingStatistics{}
	}
	slices.Sort(values)
	return timingStatistics{Count: len(values), Median: quantile(values, 0.5), P95: quantile(values, 0.95)}
}

func quantile(sorted []float64, fraction float64) *float64 {
	rank := fraction * float64(len(sorted)-1)
	lower := int(rank)
	upper := min(lower+1, len(sorted)-1)
	return new(sorted[lower] + (sorted[upper]-sorted[lower])*(rank-float64(lower)))
}

func runLatency(stdin io.Reader, stdout, stderr io.Writer, required []string) int {
	if len(required) == 0 {
		required = []string{laneVerify, "sonar"}
	}
	samples, err := readCohort(stdin, required)
	if err != nil {
		_, _ = fmt.Fprintln(stderr, "ci-latency-report:", err)
		return 1
	}
	encoder := json.NewEncoder(stdout)
	encoder.SetIndent("", "  ")
	if err := encoder.Encode(samples.summary()); err != nil {
		return 1
	}
	return 0
}

func readCohort(input io.Reader, required []string) (latencySamples, error) {
	decoder := json.NewDecoder(input)
	first, err := decoder.Token()
	if err != nil {
		return latencySamples{}, errInvalidJSON
	}
	if first != json.Delim('[') {
		return latencySamples{}, errors.New("cohort payload must be a JSON array of {run, jobs} entries")
	}
	var samples latencySamples
	for decoder.More() {
		var raw json.RawMessage
		if err := decoder.Decode(&raw); err != nil || !validJSON(raw, 1) {
			return latencySamples{}, errInvalidJSON
		}
		if err := samples.add(raw, required); err != nil {
			return latencySamples{}, err
		}
	}
	if token, err := decoder.Token(); err != nil || token != json.Delim(']') || !decoderEOF(decoder) {
		return latencySamples{}, errInvalidJSON
	}
	return samples, nil
}

func validJSON(raw []byte, depth int) bool {
	if !utf8.Valid(raw) {
		return false
	}
	check := json.NewDecoder(bytes.NewReader(raw))
	check.UseNumber()
	for {
		value, err := check.Token()
		if errors.Is(err, io.EOF) {
			return true
		}
		if err != nil {
			return false
		}
		if !validToken(value, &depth) {
			return false
		}
	}
}

func validToken(value json.Token, depth *int) bool {
	switch token := value.(type) {
	case json.Delim:
		if token == '[' || token == '{' {
			*depth++
		} else {
			*depth--
		}
		return *depth < 1000
	case json.Number:
		literal := strings.TrimPrefix(string(token), "-")
		return len(literal) <= 4300 || strings.ContainsAny(literal, ".eE")
	default:
		return true
	}
}

func decoderEOF(decoder *json.Decoder) bool {
	_, err := decoder.Token()
	return errors.Is(err, io.EOF)
}

type workflowRun struct {
	Attempt   json.RawMessage `json:"run_attempt"`
	CreatedAt json.RawMessage `json:"created_at"`
	StartedAt json.RawMessage `json:"run_started_at"`
}

type workflowJob struct {
	Name        json.RawMessage `json:"name"`
	Conclusion  json.RawMessage `json:"conclusion"`
	CompletedAt json.RawMessage `json:"completed_at"`
}

type cohortEntry struct {
	Run  *workflowRun    `json:"run"`
	Jobs json.RawMessage `json:"jobs"`
}

func (s *latencySamples) add(raw json.RawMessage, required []string) error {
	var entry cohortEntry
	if err := jsonv2.Unmarshal(raw, &entry, jsontext.AllowDuplicateNames(true)); err != nil || entry.Run == nil {
		return errors.New("each cohort entry must be an object with a 'run' object")
	}
	jobs, err := workflowJobs(entry.Jobs)
	if err != nil {
		return err
	}
	s.runs++
	attempt := attemptKind(entry.Run.Attempt)
	if attempt == 2 {
		s.reruns++
	}
	started := parseTimestamp(entry.Run.StartedAt)
	if attempt == 1 {
		created := parseTimestamp(entry.Run.CreatedAt)
		if started == nil {
			started = created
		}
		queue, measured, err := elapsed(created, started)
		if err != nil {
			return err
		}
		if measured {
			s.queue = append(s.queue, queue)
		}
	}
	return s.addJobs(started, jobs, required)
}

func workflowJobs(raw json.RawMessage) ([]*workflowJob, error) {
	if len(raw) == 0 || bytes.Equal(raw, []byte("null")) {
		return nil, nil
	}
	var items []json.RawMessage
	if err := json.Unmarshal(raw, &items); err != nil {
		return nil, errors.New("cohort entry 'jobs' must be a JSON array")
	}
	jobs := make([]*workflowJob, 0, len(items))
	for _, item := range items {
		var job *workflowJob
		if err := jsonv2.Unmarshal(item, &job, jsontext.AllowDuplicateNames(true)); err != nil || job == nil {
			return nil, errors.New("cohort entry 'jobs' must contain only objects")
		}
		jobs = append(jobs, job)
	}
	return jobs, nil
}

func attemptKind(raw json.RawMessage) int {
	text := string(raw)
	if text == "" || text == "null" || text == "1" {
		return 1
	}
	if text == "0" || strings.Trim(text, "0123456789") != "" {
		return 0
	}
	return 2
}

func appendMetric(values []float64, value *float64) []float64 {
	if value != nil {
		return append(values, *value)
	}
	return values
}

type timestamp struct {
	time  time.Time
	aware bool
}

func parseTimestamp(raw json.RawMessage) *timestamp {
	// ISO 8601 readers accept a single Unicode character between the date and time.
	text := calendarWeekDate(strings.ReplaceAll(stringValue(raw), "Z", "+00:00"))
	date, clock, hasTime := strings.Cut(isoDateTimeSeparator.ReplaceAllString(text, "${1}T"), "T")
	zone := strings.IndexAny(clock, "+-")
	var offset time.Duration
	if zone >= 0 {
		var ok bool
		offset, ok = parseUTCOffset(clock[zone:])
		if !ok {
			return nil
		}
		clock = clock[:zone]
	}
	parsed, ok := parseLocalTimestamp(date, clock, hasTime)
	if !ok || parsed.Year() == 0 {
		return nil
	}
	return &timestamp{time: parsed.Truncate(time.Microsecond).Add(-offset), aware: zone >= 0}
}

func parseLocalTimestamp(date, clock string, hasTime bool) (time.Time, bool) {
	layout := "20060102"
	if len(date) == len(time.DateOnly) {
		layout = time.DateOnly
	}
	if !hasTime {
		parsed, err := time.Parse(layout, date)
		return parsed, err == nil
	}
	// Go accepts one-digit hours in some layouts. The reference requires two.
	if len(clock) < 2 || clock[1] < '0' || clock[1] > '9' {
		return time.Time{}, false
	}
	for _, clockLayout := range [...]string{"T15:04:05", "T150405", "T15:04", "T1504", "T15"} {
		if parsed, err := time.Parse(layout+clockLayout, date+"T"+clock); err == nil {
			return parsed, true
		}
	}
	return time.Time{}, false
}

func parseUTCOffset(zone string) (time.Duration, bool) {
	if !isoUTCOffset.MatchString(zone) {
		return 0, false
	}
	digits := strings.ReplaceAll(zone[1:], ":", "")
	var offset time.Duration
	if split := strings.IndexAny(digits, ".,"); split >= 0 {
		fraction := digits[split+1:]
		if len(fraction) > 6 {
			fraction = fraction[:6]
		}
		microseconds, _ := strconv.Atoi((fraction + "000000")[:6])
		offset = time.Duration(microseconds) * time.Microsecond
		digits = digits[:split]
	}
	units := [...]time.Duration{time.Hour, time.Minute, time.Second}
	for index := range len(digits) / 2 {
		value, _ := strconv.Atoi(digits[2*index : 2*index+2])
		offset += time.Duration(value) * units[index]
	}
	if zone[0] == '-' {
		offset = -offset
	}
	return offset, offset > -24*time.Hour && offset < 24*time.Hour
}

func calendarWeekDate(text string) string {
	fields := isoWeekDate.FindStringSubmatch(text)
	if len(fields) == 0 {
		return text
	}
	year, _ := strconv.Atoi(fields[1])
	week, _ := strconv.Atoi(fields[3])
	weekday := 1
	if fields[4] != "" {
		if strings.HasPrefix(fields[4], "-") != (fields[2] == "-") {
			return ""
		}
		weekday, _ = strconv.Atoi(strings.TrimPrefix(fields[4], "-"))
	}
	if year == 0 || week < 1 || week > 53 {
		return ""
	}
	// January 4 belongs to ISO week 1. Its weekday gives the Monday of that week.
	jan4 := time.Date(year, time.January, 4, 0, 0, 0, 0, time.UTC)
	fromMonday := (int(jan4.Weekday()) + 6) % 7
	day := jan4.AddDate(0, 0, (week-1)*7+weekday-1-fromMonday)
	if isoYear, isoWeek := day.ISOWeek(); isoYear != year || isoWeek != week || day.Year() > 9999 {
		return ""
	}
	return day.Format(time.DateOnly) + text[len(fields[0]):]
}

func elapsed(start, end *timestamp) (float64, bool, error) {
	if start == nil || end == nil {
		return 0, false, nil
	}
	if start.aware != end.aware {
		return 0, false, errors.New("cohort timestamps must all have a UTC offset or all have no UTC offset")
	}
	if end.time.Before(start.time) {
		return 0, false, nil
	}
	seconds := float64(end.time.UnixMicro()-start.time.UnixMicro()) / 1e6
	return seconds, true, nil
}

func stringValue(raw json.RawMessage) string {
	var value string
	_ = json.Unmarshal(raw, &value)
	return value
}

func (s *latencySamples) addJobs(started *timestamp, jobs []*workflowJob, required []string) error {
	var execution, firstFailure, finalRequired *float64
	for _, job := range jobs {
		seconds, measured, err := elapsed(started, parseTimestamp(job.CompletedAt))
		if err != nil {
			return err
		}
		if !measured {
			continue
		}
		name, err := latencyJobName(job.Name)
		if err != nil {
			return err
		}
		conclusion := stringValue(job.Conclusion)
		isRequired := slices.Contains(required, name)
		execution = extreme(execution, &seconds, true)
		if conclusion == "failure" && (isRequired || name == "fast-feedback") {
			firstFailure = extreme(firstFailure, &seconds, false)
		}
		if isRequired && (conclusion == "success" || conclusion == "failure") {
			finalRequired = extreme(finalRequired, &seconds, true)
		}
	}
	s.execution = appendMetric(s.execution, execution)
	s.failure = appendMetric(s.failure, firstFailure)
	s.required = appendMetric(s.required, finalRequired)
	return nil
}

func latencyJobName(raw json.RawMessage) (string, error) {
	if len(raw) == 0 {
		return "", nil
	}
	name, err := governance.PythonJSONValueString(raw)
	if err != nil {
		return "", errors.New("cohort job name could not be decoded")
	}
	return name, nil
}

func extreme(previous, next *float64, largest bool) *float64 {
	if previous == nil || (largest && *next > *previous) || (!largest && *next < *previous) {
		return next
	}
	return previous
}
