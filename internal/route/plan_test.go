// SPDX-License-Identifier: Apache-2.0

package route

import (
	"strings"
	"testing"
)

func TestParseRegistryRefuses(t *testing.T) {
	good := `{"version":1,"plans":[{"id":"a","provider":"v","model":"m","kinds":["*"],"order":1,"headroom":2}]}`
	if _, err := ParseRegistry([]byte(good)); err != nil {
		t.Fatal(err)
	}
	cases := map[string]string{
		"not supported":  strings.Replace(good, `"version":1`, `"version":2`, 1),
		"no plans":       `{"version":1,"plans":[]}`,
		"unknown field":  strings.Replace(good, `"order":1`, `"order":1,"api_key":"x"`, 1),
		"must be lower":  strings.Replace(good, `"id":"a"`, `"id":"A b"`, 1),
		"listed twice":   strings.Replace(good, `]}`, `,{"id":"a","model":"m","kinds":["*"]}]}`, 1),
		"model is empty": strings.Replace(good, `"model":"m"`, `"model":" "`, 1),
		"kinds is empty": strings.Replace(good, `["*"]`, `[]`, 1),
		"an empty kind":  strings.Replace(good, `["*"]`, `[""]`, 1),
		"headroom":       strings.Replace(good, `"headroom":2`, `"headroom":100`, 1),
		"after the":      good + `{}`,
	}
	for want, text := range cases {
		if _, err := ParseRegistry([]byte(text)); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: got %v", want, err)
		}
	}
}

func TestParseReadingsRefuses(t *testing.T) {
	good := `{"plan":"a","at":1800000000,"windows":{"weekly":{"used":10,"reset":1800003600}}}`
	got, err := ParseReadings([]byte("\n" + good + "\n\n" + good + "\n"))
	if err != nil || len(got) != 2 || got[1].Windows["weekly"].Used != 10 {
		t.Fatalf("%+v %v", got, err)
	}
	cases := map[string]string{
		"line 2: no plan":         good + "\n" + strings.Replace(good, `"plan":"a"`, `"plan":""`, 1),
		"line 1: no reading time": strings.Replace(good, `"at":1800000000`, `"at":0`, 1),
		"line 3":                  good + "\n\n{not json",
		"unknown field":           strings.Replace(good, `"plan":"a"`, `"plan":"a","token":"x"`, 1),
		"more than one value":     good + " " + good,
		"line 1":                  strings.Replace(good, `"used":10`, `"used":"10"`, 1),
	}
	for want, text := range cases {
		if _, err := ParseReadings([]byte(text)); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: got %v", want, err)
		}
	}
	if _, err := ParseReadings([]byte(strings.Repeat("x", maxLine+10))); err == nil {
		t.Error("a line over the cap must be refused")
	}
}
