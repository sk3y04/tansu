package main

// cookies inspects a Netscape cookie export: what it holds, what has expired
// and what is about to. Read-only; the extractors reload the file per request
// anyway, so there is nothing to refresh or persist here.

import (
	"fmt"
	"time"

	"github.com/spf13/cobra"

	"github.com/sk3y04/provenance-engine/internal/extractor"
)

func cookiesCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "cookies FILE",
		Short: "Inspect a Netscape cookies.txt export",
		Long: "Parses the cookie export the extractors use and reports what it\n" +
			"holds: total, expired and soon-to-expire counts plus the domain spread.\n" +
			"The first useful check when a native extractor reports an auth failure.\n" +
			"Read-only: the file is never written back.",
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			summary, err := extractor.InspectCookies(args[0], flagCookiesWindow)
			if err != nil {
				return err
			}
			fmt.Printf("%s: %d cookie(s) across %d domain(s)\n", args[0], summary.Total, len(summary.Domains))
			if summary.Expired > 0 {
				fmt.Printf("  expired: %d — refresh the export before blaming the site\n", summary.Expired)
			}
			if summary.ExpiringSoon > 0 {
				fmt.Printf("  expiring within %s: %d\n", summary.Window, summary.ExpiringSoon)
			}
			for _, d := range summary.Domains {
				fmt.Printf("  %s (%d)\n", d.Domain, d.Count)
			}
			return nil
		},
	}
	cmd.Flags().DurationVar(&flagCookiesWindow, "window", 168*time.Hour,
		"Report cookies expiring within this window as \"soon\" (e.g. 24h, 168h)")
	return cmd
}
