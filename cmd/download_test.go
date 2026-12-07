package cmd

import "testing"

func TestExtractQueryId(t *testing.T) {
	cases := []struct {
		url      string
		wantID   string
		wantType QueryType
	}{
		{
			url:      "https://www.ardaudiothek.de/sendung/j-r-r-tolkien-der-herr-der-ringe-fantasy-hoerspiel-klassiker/12197351/",
			wantID:   "12197351",
			wantType: Program,
		},
		{
			url:      "https://www.ardsounds.de/sendung/urn:ard:show:8103e24c954e0404/",
			wantID:   "urn:ard:show:8103e24c954e0404",
			wantType: Program,
		},
		{
			url:      "https://www.ardsounds.de/episode/urn:ard:episode:fc0f3d73ee941270/",
			wantID:   "urn:ard:episode:fc0f3d73ee941270",
			wantType: Episode,
		},
		{
			url:      "https://www.ardaudiothek.de/sammlung/krimi/99887766?foo=bar",
			wantID:   "99887766",
			wantType: Collection,
		},
		{
			url:      "https://www.ardsounds.de/sammlung/urn:ard:editorialCollection:abc123",
			wantID:   "urn:ard:editorialCollection:abc123",
			wantType: Collection,
		},
		{
			url:      "https://example.com/other/123",
			wantID:   "",
			wantType: Unknown,
		},
	}

	for _, tc := range cases {
		gotID, gotType := extractQueryId(tc.url)
		if gotID != tc.wantID || gotType != tc.wantType {
			t.Errorf("extractQueryId(%q) = (%q, %v), want (%q, %v)", tc.url, gotID, gotType, tc.wantID, tc.wantType)
		}
	}
}
