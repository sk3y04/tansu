package extractor

import "testing"

// TestCookiesFromBrowserIsAVocabulary pins the browser list: yt-dlp's own grammar
// accepts a keyring suffix and a profile path, either of which would let the value
// choose a directory to read, so anything outside the list is refused.
func TestCookiesFromBrowserIsAVocabulary(t *testing.T) {
	for _, browser := range []string{"chrome", "Firefox", " safari ", "chromium", "brave"} {
		args, err := cookiesFromBrowserArgs(browser)
		if err != nil {
			t.Errorf("%q: %v", browser, err)
			continue
		}
		if len(args) != 2 || args[0] != "--cookies-from-browser" {
			t.Errorf("%q: args = %v", browser, args)
		}
	}
	if args, err := cookiesFromBrowserArgs(""); err != nil || args != nil {
		t.Errorf("empty: args = %v, err = %v", args, err)
	}
	for _, bad := range []string{
		"chrome+gnomekeyring",
		"chrome:/home/me/.config",
		"../../etc",
		"firefox:default-release",
		"netscape-cookies.txt",
	} {
		if _, err := cookiesFromBrowserArgs(bad); err == nil {
			t.Errorf("%q: want a refusal", bad)
		}
	}
}
