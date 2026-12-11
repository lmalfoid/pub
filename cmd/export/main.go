// export writes chapters from the manuscript to content/chNN.json.
// Only the chapters named by -upto are exported, so a chapter goes public
// only when its number is raised here.
//
//	go run ./cmd/export -src ../lucretia-malfoy.md -upto 1
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"os"
	"path/filepath"

	"github.com/lmalfoid/pub/internal/book"
)

func main() {
	src := flag.String("src", "../lucretia-malfoy.md", "manuscript")
	out := flag.String("out", "content", "output directory")
	upto := flag.Int("upto", 0, "export chapters 1..upto (required: the export replaces content/)")
	flag.Parse()

	md, err := os.ReadFile(*src)
	if err != nil {
		log.Fatal(err)
	}
	chs, err := book.Parse(string(md))
	if err != nil {
		log.Fatal(err)
	}
	if *upto < 1 || *upto > len(chs) {
		log.Fatalf("-upto %d: want 1..%d", *upto, len(chs))
	}
	if err := os.MkdirAll(*out, 0o755); err != nil {
		log.Fatal(err)
	}
	old, _ := filepath.Glob(filepath.Join(*out, "ch*.json"))
	for _, f := range old {
		if err := os.Remove(f); err != nil {
			log.Fatal(err)
		}
	}
	for _, c := range chs[:*upto] {
		b, err := json.MarshalIndent(c, "", " ")
		if err != nil {
			log.Fatal(err)
		}
		p := filepath.Join(*out, fmt.Sprintf("ch%02d.json", c.N))
		if err := os.WriteFile(p, append(b, '\n'), 0o644); err != nil {
			log.Fatal(err)
		}
		fmt.Println("wrote", p)
	}
}
