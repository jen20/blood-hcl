package main

import (
	"fmt"
	"math/rand"
	"strings"

	"github.com/zclconf/go-cty/cty/function/stdlib"
)

// dates writes the rows of dates.tsv, the calls of formatdate and timeadd. The text
// of an error about a timestamp or a duration is different in Blood.
func dates(path string) error {
	rows, err := newStdlibRows(path)
	if err != nil {
		return err
	}
	format := func(text, time string) {
		rows.call("formatdate", stdlib.FormatDateFunc, stringWordOf(text), stringWordOf(time))
	}
	add := func(time, duration string) {
		rows.call("timeadd", stdlib.TimeAddFunc, stringWordOf(time), stringWordOf(duration))
	}

	times := []string{
		"2006-01-02T15:04:05Z", "2006-01-02T15:04:05-07:00", "1970-01-01T00:00:00Z", "1969-12-31T23:59:59.999999999Z", "1969-12-31T23:59:59+05:30",
		"0000-01-01T00:00:00Z", "0000-02-29T12:00:00-00:30", "0000-12-31T23:59:59+23:59", "9999-12-31T23:59:59Z", "9999-12-31T23:59:59-23:59", "1900-02-28T01:02:03Z",
		"2000-02-29T00:30:00+00:59", "2024-02-29T12:00:00Z", "2023-03-01T13:00:00.5-11:00", "1600-03-01T11:59:59Z", "1582-10-15T06:07:08-00:00", "2006-01-02T15:04:05+00:00",
		"1883-11-18T12:03:58.123456789123-04:56", "0099-07-04T05:06:07Z", "2100-12-25T10:20:30.000000001+14:00", "1969-12-31T00:00:00.5Z",
	}
	formats := []string{
		"YYYY-MM-DD'T'hh:mm:ssZ", "YY M D h H m s", "YYYY MMM MMMM EEE EEEE", "hh HH AA aa mm ss", "Z ZZZ ZZZZ ZZZZZ", "EEE, DD MMM YYYY hh:mm:ss ZZZ", "'It''s' YYYY",
	}
	for _, time := range times {
		for _, text := range formats {
			format(text, time)
		}
	}
	for _, text := range []string{
		"", " ", "''", "'", "'''", "''''", "'''''", "'a", "'a'", "'a''", "'a'''", "'a''b'", "'a'b", "a''", "''a", "'' ''", "é", "'é'", "1234 -/.", "YYYY'é'YY",
	} {
		format(text, times[1])
	}
	for letter := byte('A'); letter <= 'z'; letter++ {
		if letter > 'Z' && letter < 'a' {
			continue
		}
		for n := 1; n <= 6; n++ {
			format(strings.Repeat(string(letter), n), times[13])
		}
	}
	bad := []string{
		"", "2", "20", "200a", "2006", "2006-", "2006/01/02", "2006-1-02T15:04:05Z", "2006-13-02T15:04:05Z", "2006-00-02T15:04:05Z", "2006-01-32T15:04:05Z", "2006-01-00T15:04:05Z",
		"2006-02-29T15:04:05Z", "1900-02-29T15:04:05Z", "2006-04-31T15:04:05Z", "2006-01-02", "2006-01-02 15:04:05Z", "2006-01-02t15:04:05Z", "2006-01-02T", "2006-01-02T1:04:05Z",
		"2006-01-02T24:04:05Z", "2006-01-02T15", "2006-01-02T15:", "2006-01-02T15:4:05Z", "2006-01-02T15:60:05Z", "2006-01-02T15:04", "2006-01-02T15:04Z", "2006-01-02T15:04:5Z",
		"2006-01-02T15:04:60Z", "2006-01-02T15:04:05", "2006-01-02T15:04:05z", "2006-01-02T15:04:05.Z", "2006-01-02T15:04:05,5Z", "2006-01-02T15:04:05.5", "2006-01-02T15:04:05+7:00",
		"2006-01-02T15:04:05+0700", "2006-01-02T15:04:05+07", "2006-01-02T15:04:05+24:00", "2006-01-02T15:04:05+07:60", "2006-01-02T15:04:05-07:00Z", "2006-01-02T15:04:05ZZ", " 2006-01-02T15:04:05Z",
		"2006-01-02T15:04:05Z ", "-2006-01-02T15:04:05Z", "12006-01-02T15:04:05Z", "é006-01-02T15:04:05Z", "２006-01-02T15:04:05Z",
	}
	for _, time := range bad {
		format("YYYY", time)
		format("Q", time)
		add(time, "1h")
		add(time, "x")
	}
	durations := []string{
		"0", "+0", "-0", "0s", "1ns", "-1ns", "1s", "-1s", "1.5h", "-2h5m", "1h30m15s500ms", "24h", "-24h", "8760h", "999999999ns", "1000000000ns", "1us", "1µs", "1μs", ".5s", "5.s", "1.s", "-.5h",
		"2562047h47m16.854775807s", "-2562047h47m16.854775808s", "9223372036854775807ns", "-9223372036854775808ns", "0.9999999999999999999999s", "1.00000000000000000000000001h", "3000000h",
		"9223372036854775808ns", "-9223372036854775809ns", "2562047h47m16.854775808s", "99999999999999999999h", "", "+", "-", ".", ".s", "1", "1x", "1hh", "h", "1h 5m", "--1h", "1h-5m", "1e3s", "1d", "1.5", "1.h", "00001h", "1H",
		"9223372036854775807ns1ns", "4611686018427387904ns4611686018427387904ns", "-4611686018427387904ns4611686018427387904ns", "0.3333333333333333333h", "0.100000000000000000000h", "0.830103483285477580700h",
	}
	for _, duration := range durations {
		for i, time := range times {
			if i%3 == 0 {
				add(time, duration)
			}
		}
	}
	// The largest and smallest parts of a duration, alone and together. A sum of 2^64
	// nanoseconds wraps around to zero.
	parts := []string{
		"0ns", "1ns", "1h", "9223372036854775806ns", "9223372036854775807ns", "9223372036854775808ns", "9223372036854775809ns", "18446744073709551615ns", "18446744073709551616ns",
		"9223372036854775us", "9223372036854776us", "9223372036854ms", "9223372036855ms", "9223372036s", "9223372037s", "153722867m", "153722868m", "2562047h", "2562048h",
		"9223372036854775.807us", "9223372036854775.808us", "9223372036854775.809us", "9223372036.854775808s", "153722867.280912930133333m", "2562047.788015215302h", "2562047.999999999999999999999h",
		"0.9223372036854775807s", "0.9223372036854775808h", "0.9223372036854775809h", ".99999999999999999999h", "." + strings.Repeat("0", 400) + "1h", "9223372036854775808.5ns", "0.5ns",
	}
	for _, sign := range []string{"", "-", "+"} {
		for _, a := range parts {
			add(times[1], sign+a)
			add("0000-01-01T00:00:00.999999999+23:59", sign+a)
			add("9999-12-31T23:59:59.999999999-23:59", sign+a)
			for _, b := range parts {
				add(times[3], sign+a+b)
			}
		}
		half := "9223372036854775808ns"
		for n := 2; n <= 5; n++ {
			add(times[0], sign+strings.Repeat(half, n))
			add(times[0], sign+strings.Repeat(half, n)+"1h")
			add(times[0], sign+"1h"+strings.Repeat(half, n))
			add(times[0], sign+strings.Repeat(half, n)+"x")
		}
	}
	for _, time := range []string{"0000-01-01T00:00:00+23:59", "0000-01-01T00:00:00.999999999-23:59", "9999-12-31T23:59:59.999999999+23:59", "9999-12-31T23:59:59.999999999-23:59"} {
		for _, text := range formats {
			format(text, time)
		}
		for _, duration := range []string{"2562047h47m16.854775807s", "-2562047h47m16.854775808s", "1ns", "-1ns", "24h", "-24h"} {
			add(time, duration)
		}
	}
	format("YYYY", "2006-01-02T15:04:05."+strings.Repeat("9", 400)+"Z")
	add("2006-01-02T15:04:05."+strings.Repeat("9", 400)+"Z", "1ns")
	special := []string{"string null", "string unknown", "string notnull", "dynamic unknown", "n:1", stringWordOf(times[1]) + " mark/a"}
	for _, a := range special {
		for _, b := range append(special, stringWordOf("1h")) {
			rows.call("formatdate", stdlib.FormatDateFunc, a, b)
			rows.call("timeadd", stdlib.TimeAddFunc, a, b)
		}
	}
	rnd := rand.New(rand.NewSource(22))
	for range 1200 {
		time := fmt.Sprintf("%04d-%02d-%02dT%02d:%02d:%02d", rnd.Intn(10000), 1+rnd.Intn(12), 1+rnd.Intn(28), rnd.Intn(24), rnd.Intn(60), rnd.Intn(60))
		if rnd.Intn(2) == 0 {
			time += fmt.Sprintf(".%d", rnd.Intn(1000000000))
		}
		time += fmt.Sprintf("%c%02d:%02d", "+-"[rnd.Intn(2)], rnd.Intn(24), rnd.Intn(60))
		format("YYYY-MM-DD EEE hh:mm:ss ZZZZZ", time)
		add(time, fmt.Sprintf("%d.%dh%d.%dm%dms%dns", rnd.Intn(4000000)-2000000, rnd.Intn(10000), rnd.Intn(500), rnd.Intn(1000), rnd.Intn(5000), rnd.Intn(1000000000)))
	}
	return rows.close()
}
