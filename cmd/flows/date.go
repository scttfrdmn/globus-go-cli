// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2025-2026 Scott Friedman and Project Contributors
package flows

import (
	"strings"
	"time"
	"unicode/utf8"
)

// localZone is the time zone dateFormat converts timestamps to: the local
// zone, which Python's datetime.astimezone() converts to. It is a variable so
// tests can fix it.
var localZone = time.Local

// dateFormat is the Python CLI's formatters.Date: a string that
// date.fromisoformat parses is printed as "YYYY-MM-DD"; otherwise one that
// datetime.fromisoformat parses is printed as "YYYY-MM-DD HH:MM:SS",
// converted to the local zone when it has an offset. Any other string is
// printed as is, and null as None.
func dateFormat(v interface{}) string {
	s, ok := v.(string)
	if !ok {
		return pyStr(v)
	}
	if d, ok := parseISODate(s); ok {
		return d.Format("2006-01-02")
	}
	t, ok := parseISODateTime(s)
	if !ok {
		return s
	}
	return t.Format("2006-01-02 15:04:05")
}

// parseISODate parses s as Python's date.fromisoformat does: YYYY-MM-DD,
// YYYYMMDD, or an ISO week date, YYYY-Www[-D] or YYYYWww[D].
func parseISODate(s string) (time.Time, bool) {
	if n := len(s); n != 7 && n != 8 && n != 10 {
		return time.Time{}, false
	}
	year := digits(s[0:4])
	hasSep := s[4] == '-'
	pos := 4
	if hasSep {
		pos++
	}
	if s[pos] == 'W' {
		pos++
		week := digitsAt(s, pos, 2)
		pos += 2
		day := 1
		if len(s) > pos {
			if (s[pos] == '-') != hasSep {
				return time.Time{}, false
			}
			if hasSep {
				pos++
			}
			day = digitsAt(s, pos, 1)
		}
		return isoWeekDate(year, week, day)
	}
	month := digitsAt(s, pos, 2)
	pos += 2
	if (pos < len(s) && s[pos] == '-') != hasSep {
		return time.Time{}, false
	}
	if hasSep {
		pos++
	}
	return validDate(year, month, digitsAt(s, pos, 2))
}

// parseISODateTime parses s as CPython's datetime.fromisoformat does: a date
// as parseISODate reads it, then any one separator character and a time,
// HH[:MM[:SS[.ffffff]]] or HH[MM[SS[.ffffff]]] ("." or "," before any number
// of fraction digits, of which six are kept), with an optional offset, Z or
// ±HH[:MM[:SS[.ffffff]]] (or the same without colons). A time of 24:00 is
// midnight of the next day. A timestamp with an offset is returned in
// localZone.
func parseISODateTime(s string) (time.Time, bool) {
	if len(s) < 7 {
		return time.Time{}, false
	}
	sep, ok := isoDateTimeSeparator(s)
	if !ok {
		return time.Time{}, false
	}
	date, ok := parseISODate(s[:sep])
	if !ok {
		return time.Time{}, false
	}
	if sep == len(s) {
		return date, true
	}
	_, sepLen := utf8.DecodeRuneInString(s[sep:])
	clock := s[sep+sepLen:]
	if len(clock) < 2 {
		return time.Time{}, false
	}
	for i := 0; i < len(clock); i++ {
		if clock[i] >= utf8.RuneSelf {
			return time.Time{}, false
		}
	}

	// The offset starts at the first "-", else the first "+", else the
	// first "Z", as _parse_isoformat_time finds it.
	tzPos := strings.IndexByte(clock, '-')
	if tzPos < 0 {
		tzPos = strings.IndexByte(clock, '+')
	}
	if tzPos < 0 {
		tzPos = strings.IndexByte(clock, 'Z')
	}
	timeStr := clock
	if tzPos >= 0 {
		timeStr = clock[:tzPos]
	}
	hms, ok := parseHHMMSSFF(timeStr)
	if !ok {
		return time.Time{}, false
	}

	aware := false
	var offset time.Duration
	switch {
	case tzPos < 0:
	case tzPos == len(clock)-1 && clock[tzPos] == 'Z':
		aware = true
	default:
		tz := clock[tzPos+1:]
		if n := len(tz); n == 0 || n == 1 || n == 3 || clock[tzPos] == 'Z' {
			return time.Time{}, false
		}
		off, ok := parseHHMMSSFF(tz)
		if !ok || off[0] > 23 || off[1] > 59 || off[2] > 59 {
			return time.Time{}, false
		}
		offset = time.Duration(off[0])*time.Hour + time.Duration(off[1])*time.Minute +
			time.Duration(off[2])*time.Second + time.Duration(off[3])*time.Microsecond
		if clock[tzPos] == '-' {
			offset = -offset
		}
		aware = true
	}

	hour, minute, sec, usec := hms[0], hms[1], hms[2], hms[3]
	nextDay := false
	if hour == 24 {
		if minute != 0 || sec != 0 || usec != 0 {
			return time.Time{}, false
		}
		hour, nextDay = 0, true
	}
	if hour > 23 || minute > 59 || sec > 59 {
		return time.Time{}, false
	}
	t := time.Date(date.Year(), date.Month(), date.Day(), hour, minute, sec, usec*1000, time.UTC)
	if nextDay {
		t = t.AddDate(0, 0, 1)
	}
	if aware {
		// The wall time is offset from UTC; show its instant in localZone.
		t = t.Add(-offset).In(localZone)
	}
	return t, true
}

// isoDateTimeSeparator returns the index of the character between the date
// and the time of s (len(s) when s is only a date), as Python's
// _find_isoformat_datetime_separator finds it.
func isoDateTimeSeparator(s string) (int, bool) {
	n := len(s)
	if n == 7 {
		return 7, true
	}
	if s[4] == '-' {
		if s[5] != 'W' {
			return 10, true
		}
		if n > 8 && s[8] == '-' {
			if n == 9 {
				return 0, false
			}
			// YYYY-Www-##: a hyphen separator at 8 before the time,
			// rather than a weekday.
			if n > 10 && isDigit(s[10]) {
				return 8, true
			}
			return 10, true
		}
		return 8, true
	}
	if s[4] != 'W' {
		return 8, true
	}
	idx := 7
	for idx < n && isDigit(s[idx]) {
		idx++
	}
	if idx < 9 {
		return idx, true
	}
	if idx%2 == 0 {
		return 7, true
	}
	return 8, true
}

// isoWeekDate returns the date of the given ISO year, week (1 to 52, or 53
// in a long year) and weekday (1 to 7), as Python's _isoweek_to_gregorian
// does.
func isoWeekDate(year, week, day int) (time.Time, bool) {
	if year < 1 || day < 1 || day > 7 || week < 1 || week > 53 {
		return time.Time{}, false
	}
	jan1 := time.Date(year, 1, 1, 0, 0, 0, 0, time.UTC)
	if week == 53 {
		// ISO years that start on a Thursday, and leap years that start on
		// a Wednesday, have 53 weeks.
		leap := time.Date(year, 12, 31, 0, 0, 0, 0, time.UTC).YearDay() == 366
		if wd := jan1.Weekday(); wd != time.Thursday && (wd != time.Wednesday || !leap) {
			return time.Time{}, false
		}
	}
	// The Monday of week 1 is in the week of the year's first Thursday.
	fromMonday := (int(jan1.Weekday()) + 6) % 7
	monday := jan1.AddDate(0, 0, -fromMonday)
	if fromMonday > 3 {
		monday = monday.AddDate(0, 0, 7)
	}
	return monday.AddDate(0, 0, (week-1)*7+day-1), true
}

// parseHHMMSSFF parses HH[:MM[:SS[{.,}f+]]] (or the same without colons) as
// Python's _parse_hh_mm_ss_ff does, into hours, minutes, seconds and
// microseconds (fraction digits after the sixth are dropped).
func parseHHMMSSFF(s string) ([4]int, bool) {
	var comps [4]int
	pos := 0
	hasSep := false
	for comp := 0; comp < 3; comp++ {
		n := digitsAt(s, pos, 2)
		if n < 0 {
			return comps, false
		}
		comps[comp] = n
		pos += 2
		if comp == 0 {
			hasSep = pos < len(s) && s[pos] == ':'
		}
		if pos >= len(s) || comp >= 2 {
			break
		}
		if hasSep {
			if s[pos] != ':' {
				return comps, false
			}
			pos++
		}
	}
	if pos < len(s) {
		if s[pos] != '.' && s[pos] != ',' {
			return comps, false
		}
		frac := s[pos+1:]
		if !allDigits(frac) {
			return comps, false
		}
		if len(frac) > 6 {
			frac = frac[:6]
		}
		usec := digits(frac)
		for i := len(frac); i < 6; i++ {
			usec *= 10
		}
		comps[3] = usec
	}
	return comps, true
}

// digitsAt returns the value of the n ASCII digits at s[pos:], or -1 when s
// has fewer than n characters there or they are not all digits.
func digitsAt(s string, pos, n int) int {
	if pos+n > len(s) {
		return -1
	}
	return digits(s[pos : pos+n])
}

// digits returns the value of s, a string of up to nine ASCII digits, or -1
// when s is empty, longer, or holds anything else.
func digits(s string) int {
	if !allDigits(s) || len(s) > 9 {
		return -1
	}
	n := 0
	for i := 0; i < len(s); i++ {
		n = n*10 + int(s[i]-'0')
	}
	return n
}

// allDigits reports whether s is a non-empty string of ASCII digits.
func allDigits(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		if !isDigit(s[i]) {
			return false
		}
	}
	return true
}

// isDigit reports whether c is an ASCII digit.
func isDigit(c byte) bool { return c >= '0' && c <= '9' }

// validDate returns the date y-m-d when it exists (years 1 to 9999).
func validDate(y, m, d int) (time.Time, bool) {
	if y < 1 || m < 1 || m > 12 || d < 1 {
		return time.Time{}, false
	}
	t := time.Date(y, time.Month(m), d, 0, 0, 0, 0, time.UTC)
	if t.Day() != d || int(t.Month()) != m {
		return time.Time{}, false
	}
	return t, true
}
