// Writes a man page for brief and each subcommand to ./man/. goreleaser
// runs it as a before: hook so release archives ship current pages.
//
//	go run ./scripts/generate-man
package main

import (
	"fmt"
	"log"
	"os"
	"strconv"
	"time"

	"github.com/spf13/cobra/doc"

	"github.com/git-pkgs/brief/internal/cli"
)

const dirPerm = 0o755

func main() {
	date, err := buildDate()
	if err != nil {
		log.Fatal(err)
	}
	if err := generate("man", date); err != nil {
		log.Fatal(err)
	}
}

func generate(dir string, date time.Time) error {
	if err := os.MkdirAll(dir, dirPerm); err != nil {
		return err
	}
	header := &doc.GenManHeader{
		Section: "1",
		Date:    &date,
		Source:  "brief",
		Manual:  "Brief Manual",
	}

	root := cli.Root()
	root.DisableAutoGenTag = true
	// cobra only adds the completion command when it executes.
	root.InitDefaultCompletionCmd()
	return doc.GenManTree(root, header, dir)
}

// UTC so the header date does not depend on the build machine's timezone.
func buildDate() (time.Time, error) {
	epoch := os.Getenv("SOURCE_DATE_EPOCH")
	if epoch == "" {
		return time.Now().UTC(), nil
	}
	seconds, err := strconv.ParseInt(epoch, 10, 64)
	if err != nil {
		return time.Time{}, fmt.Errorf("invalid SOURCE_DATE_EPOCH: %w", err)
	}
	return time.Unix(seconds, 0).UTC(), nil
}
