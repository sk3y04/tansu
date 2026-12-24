package app

import "testing"

func TestNormalizeExtractor(t *testing.T) {
	cases := []struct {
		in   string
		want string
	}{
		{"", ExtractorGeneral},
		{"auto", ExtractorGeneral},
		{"general", ExtractorGeneral},
		{"yt-dlp", ExtractorGeneral},
		{"ytdlp", ExtractorGeneral},
		{"twitter", ExtractorTwitter},
		{"x", ExtractorTwitter},
		{"reddit", ExtractorReddit},
		{"instagram", ExtractorInstagram},
		{"ig", ExtractorInstagram},
		{"album", ExtractorAlbum},
		{" TWITTER ", ExtractorTwitter},
	}
	for _, tc := range cases {
		got, err := NormalizeExtractor(tc.in)
		if err != nil {
			t.Errorf("NormalizeExtractor(%q): %v", tc.in, err)
			continue
		}
		if got != tc.want {
			t.Errorf("NormalizeExtractor(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
	if _, err := NormalizeExtractor("youtube"); err == nil {
		t.Error("unknown extractor accepted")
	}
}

func TestValidateExtractorURL(t *testing.T) {
	cases := []struct {
		extractor string
		url       string
		ok        bool
	}{
		{ExtractorGeneral, "https://example.com/video", true},
		{ExtractorTwitter, "https://x.com/user", true},
		{ExtractorTwitter, "https://twitter.com/user/status/1234567890", true},
		{ExtractorTwitter, "#golang", true},
		{ExtractorTwitter, "x:#golang", true},
		{ExtractorTwitter, "https://www.reddit.com/r/golang", false},
		{ExtractorReddit, "https://www.reddit.com/r/golang", true},
		{ExtractorReddit, "https://old.reddit.com/user/name", true},
		{ExtractorReddit, "https://x.com/user", false},
		{ExtractorInstagram, "https://www.instagram.com/user/", true},
		{ExtractorInstagram, "https://www.instagram.com/p/SHORTCODE/", true},
		{ExtractorInstagram, "https://x.com/user", false},
		{ExtractorAlbum, "https://example.com/a/abc123", false},
	}
	for _, tc := range cases {
		err := ValidateExtractorURL(tc.extractor, tc.url)
		if tc.ok && err != nil {
			t.Errorf("ValidateExtractorURL(%q, %q) = %v, want nil", tc.extractor, tc.url, err)
		}
		if !tc.ok && err == nil {
			t.Errorf("ValidateExtractorURL(%q, %q) = nil, want error", tc.extractor, tc.url)
		}
	}
}

func TestExtractorListOptionsAreSpecific(t *testing.T) {
	list := ExtractorList()
	if len(list.Extractors) != 5 {
		t.Fatalf("extractors = %d, want 5", len(list.Extractors))
	}
	keysByID := map[string]map[string]bool{}
	for _, ext := range list.Extractors {
		keys := map[string]bool{}
		for _, opt := range ext.Options {
			keys[opt.Key] = true
		}
		keysByID[ext.ID] = keys
	}
	if !keysByID[ExtractorGeneral]["quality"] || !keysByID[ExtractorGeneral]["audioOnly"] {
		t.Errorf("general options = %v, want quality/audioOnly", keysByID[ExtractorGeneral])
	}
	if keysByID[ExtractorGeneral]["includePosts"] {
		t.Errorf("general options unexpectedly include includePosts")
	}
	for _, id := range []string{ExtractorTwitter, ExtractorReddit, ExtractorInstagram} {
		if !keysByID[id]["maxItems"] || !keysByID[id]["includePosts"] {
			t.Errorf("%s options = %v, want maxItems/includePosts", id, keysByID[id])
		}
		if keysByID[id]["quality"] {
			t.Errorf("%s options unexpectedly include quality", id)
		}
	}
	if !keysByID[ExtractorAlbum]["maxItems"] || keysByID[ExtractorAlbum]["includePosts"] {
		t.Errorf("album options = %v, want maxItems only", keysByID[ExtractorAlbum])
	}
}
