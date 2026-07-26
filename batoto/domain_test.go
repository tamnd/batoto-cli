package batoto_test

import (
	"testing"

	"github.com/tamnd/batoto-cli/batoto"
)

func TestDomainInfo(t *testing.T) {
	info := batoto.Domain{}.Info()
	if info.Scheme != "batoto" {
		t.Errorf("Scheme = %q, want batoto", info.Scheme)
	}
	if len(info.Hosts) == 0 || info.Hosts[0] != batoto.Host {
		t.Errorf("Hosts = %v, want [%s]", info.Hosts, batoto.Host)
	}
	if info.Identity.Binary != "batoto" {
		t.Errorf("Identity.Binary = %q, want batoto", info.Identity.Binary)
	}
}

func TestClassifySeriesID(t *testing.T) {
	cases := []struct {
		input   string
		wantTyp string
		wantID  string
		wantErr bool
	}{
		{"103573", "series", "103573", false},
		{"https://bato.to/series/103573", "series", "103573", false},
		{"https://bato.to/series/103573/one-piece", "series", "103573", false},
		{"https://bato.to/chapter/2089734", "chapter", "2089734", false},
		{"", "", "", true},
		{"not-a-number", "", "", true},
	}
	for _, tc := range cases {
		typ, id, err := batoto.Domain{}.Classify(tc.input)
		if tc.wantErr {
			if err == nil {
				t.Errorf("Classify(%q) expected error, got nil (typ=%q id=%q)", tc.input, typ, id)
			}
			continue
		}
		if err != nil {
			t.Errorf("Classify(%q) unexpected error: %v", tc.input, err)
			continue
		}
		if typ != tc.wantTyp || id != tc.wantID {
			t.Errorf("Classify(%q) = (%q, %q), want (%q, %q)",
				tc.input, typ, id, tc.wantTyp, tc.wantID)
		}
	}
}

func TestLocate(t *testing.T) {
	cases := []struct {
		uriType string
		id      string
		want    string
		wantErr bool
	}{
		{"series", "103573", "https://bato.to/series/103573", false},
		{"chapter", "2089734", "https://bato.to/chapter/2089734", false},
		{"unknown", "1", "", true},
	}
	for _, tc := range cases {
		got, err := batoto.Domain{}.Locate(tc.uriType, tc.id)
		if tc.wantErr {
			if err == nil {
				t.Errorf("Locate(%q, %q) expected error, got %q", tc.uriType, tc.id, got)
			}
			continue
		}
		if err != nil {
			t.Errorf("Locate(%q, %q) unexpected error: %v", tc.uriType, tc.id, err)
			continue
		}
		if got != tc.want {
			t.Errorf("Locate(%q, %q) = %q, want %q", tc.uriType, tc.id, got, tc.want)
		}
	}
}
