package library

import (
	"math"
	"strconv"
	"strings"
	"time"
)

// the conversions of strftime that C99 defines, which are the ones the reference accepts: one
// letter, or a letter after the modifier E or O.
const (
	dateConversions          = "aAbBcCdDeFgGhHIjmMnprRStTuUVwWxXyYzZ%"
	alternativeConversions   = "cCxXyY"
	alternativeDigitsSymbols = "deHImMSuUVwWy"
)

// formatDate is strftime in the C locale. it stops at the first conversion it does not know and
// returns it, with valid false.
func formatDate(text []byte, format string, moment time.Time) (result []byte, invalid string, valid bool) {
	for index := 0; index < len(format); index++ {
		if format[index] != '%' {
			text = append(text, format[index])
			continue
		}
		index++
		if index >= len(format) {
			return nil, "", false
		}
		conversion := format[index]
		if conversion == 'E' || conversion == 'O' {
			accepted := alternativeConversions
			if conversion == 'O' {
				accepted = alternativeDigitsSymbols
			}
			if index+1 >= len(format) || strings.IndexByte(accepted, format[index+1]) < 0 {
				return nil, format[index:min(index+2, len(format))], false
			}
			// in the C locale a modifier changes nothing.
			index++
			conversion = format[index]
		} else if strings.IndexByte(dateConversions, conversion) < 0 {
			return nil, format[index : index+1], false
		}
		text = appendDate(text, conversion, moment)
	}
	return text, "", true
}

func appendDate(text []byte, conversion byte, moment time.Time) []byte {
	padded := func(value, width int, padding byte) []byte {
		digits := strconv.Itoa(value)
		for range width - len(digits) {
			text = append(text, padding)
		}
		return append(text, digits...)
	}
	hour12 := (moment.Hour()+11)%12 + 1
	weekday, yearDay := int(moment.Weekday()), moment.YearDay()
	isoYear, isoWeek := moment.ISOWeek()
	switch conversion {
	case 'a':
		return append(text, moment.Weekday().String()[:3]...)
	case 'A':
		return append(text, moment.Weekday().String()...)
	case 'b', 'h':
		return append(text, moment.Month().String()[:3]...)
	case 'B':
		return append(text, moment.Month().String()...)
	case 'c':
		text, _, _ = formatDate(text, "%a %b %e %H:%M:%S %Y", moment)
	case 'C':
		return padded(moment.Year()/100, 2, '0')
	case 'd':
		return padded(moment.Day(), 2, '0')
	case 'D', 'x':
		text, _, _ = formatDate(text, "%m/%d/%y", moment)
	case 'e':
		return padded(moment.Day(), 2, ' ')
	case 'F':
		text, _, _ = formatDate(text, "%Y-%m-%d", moment)
	case 'g':
		return padded(isoYear%100, 2, '0')
	case 'G':
		return padded(isoYear, 1, '0')
	case 'H':
		return padded(moment.Hour(), 2, '0')
	case 'I':
		return padded(hour12, 2, '0')
	case 'j':
		return padded(yearDay, 3, '0')
	case 'm':
		return padded(int(moment.Month()), 2, '0')
	case 'M':
		return padded(moment.Minute(), 2, '0')
	case 'n':
		return append(text, '\n')
	case 'p':
		if moment.Hour() < 12 {
			return append(text, "AM"...)
		}
		return append(text, "PM"...)
	case 'r':
		text, _, _ = formatDate(text, "%I:%M:%S %p", moment)
	case 'R':
		text, _, _ = formatDate(text, "%H:%M", moment)
	case 'S':
		return padded(moment.Second(), 2, '0')
	case 't':
		return append(text, '\t')
	case 'T', 'X':
		text, _, _ = formatDate(text, "%H:%M:%S", moment)
	case 'u':
		return padded((weekday+6)%7+1, 1, '0')
	case 'U':
		return padded((yearDay+6-weekday)/7, 2, '0')
	case 'V':
		return padded(isoWeek, 2, '0')
	case 'w':
		return padded(weekday, 1, '0')
	case 'W':
		return padded((yearDay+6-(weekday+6)%7)/7, 2, '0')
	case 'y':
		return padded(moment.Year()%100, 2, '0')
	case 'Y':
		return padded(moment.Year(), 1, '0')
	case 'z':
		return append(text, moment.Format("-0700")...)
	case 'Z':
		name, _ := moment.Zone()
		return append(text, name...)
	case '%':
		return append(text, '%')
	}
	return text
}

// the first and the last second of the years a C program's date can hold, whose year is an int
// of 32 bits counted from 1900.
var (
	earliestDate = time.Date(math.MinInt32+1900, time.January, 1, 0, 0, 0, 0, time.UTC).Unix()
	latestDate   = time.Date(math.MaxInt32, time.December, 31, 23, 59, 59, 0, time.UTC).Unix()
)

// representable says that a time, in seconds as a clock in its zone shows them, is in a year
// that a date can hold. the year itself cannot be asked: it is an int, which on a machine where
// that is 32 bits wide comes back as some other year and not as one out of range.
func representable(seconds int64) bool { return seconds >= earliestDate && seconds <= latestDate }
