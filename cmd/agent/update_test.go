package main

import "testing"

func TestNewer(t *testing.T) {
	for _, c := range []struct {
		a, b string
		want bool
	}{{"0.0.8", "0.0.7", true}, {"0.0.7", "0.0.7", false}, {"0.0.7", "0.0.8", false}, {"0.1.0", "0.0.9", true}, {"1.0", "0.9.9", true}, {"0.1.0", "0.0.102", true}, {"0.0.102", "0.1.0", false}} {
		if newer(c.a, c.b) != c.want {
			t.Errorf("newer(%s,%s) != %v", c.a, c.b, c.want)
		}
	}
}
