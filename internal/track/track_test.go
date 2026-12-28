package track

import "testing"

func TestSameMajorAndMinor(t *testing.T) {
	if !Same("159.0.8154.113", "159", "major") {
		t.Fatal("chrome patch should stay on major 159")
	}
	if Same("160.0.1.1", "159.0.8154.113", "major") {
		t.Fatal("chrome 160 should leave major 159")
	}
	if !Same("5.2611.31", "5.2611.30", "minor") {
		t.Fatal("company portal patch should stay on 5.2611")
	}
	if Same("5.2612.0", "5.2611.30", "minor") {
		t.Fatal("company portal 5.2612 should leave minor 5.2611")
	}
	if Line("5.2611.30", "major") != "5" {
		t.Fatalf("major line %s", Line("5.2611.30", "major"))
	}
	if Line("2026.11", "minor") != "2026.11" {
		t.Fatalf("minor line %s", Line("2026.11", "minor"))
	}
}
