package main

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"os"
	"strings"

	"github.com/egoist/mygo"
	"painless-new/internal/app"
)

//go:embed mygo.json
var embeddedManifest []byte

func appVersion() string {
	if v := strings.TrimSpace(mygo.App.Version()); v != "" {
		return v
	}
	var manifest struct {
		Version string `json:"version"`
	}
	if err := json.Unmarshal(embeddedManifest, &manifest); err == nil {
		if v := strings.TrimSpace(manifest.Version); v != "" {
			return v
		}
	}
	return "dev"
}

func handleCLI(args []string, out io.Writer) bool {
	for _, arg := range args {
		switch arg {
		case "--version", "-version", "-v":
			_, _ = fmt.Fprintf(out, "painless %s\n", appVersion())
			return true
		}
	}
	return false
}

func main() {
	if handleCLI(os.Args[1:], os.Stdout) {
		return
	}
	mygo.App.WhenReady(func() {
		app.Open()
	})
	if err := mygo.App.Run(); err != nil {
		log.Fatal(err)
	}
}
