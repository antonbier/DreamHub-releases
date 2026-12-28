package iptv

import "testing"

func TestIsAdultGroup(t *testing.T) {
	for _, g := range []string{"XXX | After Dark", "xxx", "Adult", "DE | Erotik", "Adults 18+", "Porn HD", "18+", "+18 Movies", "IT: Erotico", "Playboy TV", "Sex & Crime"} {
		if !IsAdultGroup(g) {
			t.Errorf("%q should be adult", g)
		}
	}
	for _, g := range []string{"", "DE | News", "Sport", "Essex Local", "Sussex TV", "Adulthood Docs", "Madulta", "Kinder", "Nachrichten", "Sextant Channel", "Filme 1980", "Class of 2018"} {
		if IsAdultGroup(g) {
			t.Errorf("%q should not be adult", g)
		}
	}
}

func TestIsAdultChannel(t *testing.T) {
	if !IsAdultChannel("XXX | After Dark", "After Dark 01") {
		t.Error("the group decides")
	}
	if !IsAdultChannel("Sonstiges", "Hustler TV") {
		t.Error("a plain name in an unmarked group")
	}
	if IsAdultChannel("Sonstiges", "ORF 1") {
		t.Error("an ordinary channel")
	}
}
