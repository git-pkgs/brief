package cli

import (
	"os"

	"github.com/spf13/cobra"

	"github.com/git-pkgs/brief"
	"github.com/git-pkgs/brief/detect"
	"github.com/git-pkgs/brief/report"
)

func newMissingCmd() *cobra.Command {
	return newDetectionCmd("missing", "Show recommended tooling gaps",
		func(engine *detect.Engine, r *brief.Report, format outputFormat) {
			mr := engine.Missing(r)

			switch format {
			case formatMarkdown:
				report.MissingMarkdown(os.Stdout, mr)
			case formatJSON:
				writeJSONOrExit(report.MissingJSON(os.Stdout, mr))
			default:
				report.MissingHuman(os.Stdout, mr)
			}
		})
}
