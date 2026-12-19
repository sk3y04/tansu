package extractor

// Cookie inspection: the extractors already reload the cookie file per
// request, so "refresh" never needed a jar; what was missing is the ability
// to ask what an export holds before blaming the site for an auth failure.

import (
	"fmt"
	"sort"
	"time"
)

// CookieDomain is one domain and how many cookies it carries.
type CookieDomain struct {
	Domain string
	Count  int
}

// CookieSummary reports what a Netscape cookie export holds.
type CookieSummary struct {
	Total        int
	Expired      int
	ExpiringSoon int
	Window       time.Duration
	Domains      []CookieDomain
}

// InspectCookies parses a Netscape cookie export and summarizes it: the
// counts an auth failure hinges on (total, expired, expiring within the
// window) and the domain spread, sorted by count then name. It never writes
// the file back.
func InspectCookies(path string, expiringWithin time.Duration) (CookieSummary, error) {
	cookies, err := loadNetscapeCookies(path)
	if err != nil {
		return CookieSummary{}, fmt.Errorf("load cookies: %w", err)
	}
	now := time.Now()
	soon := now.Add(expiringWithin).Unix()
	sum := CookieSummary{Window: expiringWithin}
	counts := map[string]int{}
	for _, ck := range cookies {
		sum.Total++
		counts[ck.Domain]++
		switch {
		case ck.Expires > 0 && ck.Expires < now.Unix():
			sum.Expired++
		case ck.Expires > 0 && ck.Expires < soon:
			sum.ExpiringSoon++
		}
	}
	for domain, count := range counts {
		sum.Domains = append(sum.Domains, CookieDomain{Domain: domain, Count: count})
	}
	sort.Slice(sum.Domains, func(i, j int) bool {
		if sum.Domains[i].Count != sum.Domains[j].Count {
			return sum.Domains[i].Count > sum.Domains[j].Count
		}
		return sum.Domains[i].Domain < sum.Domains[j].Domain
	})
	return sum, nil
}
