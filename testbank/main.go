// Command testbank runs previews inside TrialYard's own Docker engine, each
// behind the gate at https://<name>.<domain>/, and removes them again once
// they are older than the bank's lifetime.
package main

import (
	"encoding/json"
	"fmt"
	"os"
	"strconv"
	"text/tabwriter"
	"time"
)

const usage = `usage: testbank <command>

  run [--keep] <name> <image> [port] [-- <docker run options>]
                   start a preview at https://<name>.<domain>/, replacing one
                   of the same name; the port defaults to the image's lowest
                   exposed TCP port, or 80
  ls [--json]      list everything in the bank
  rm <name>        remove a preview and its anonymous volumes
  restart <name>   restart a preview
  keep <name>      spare a preview from the reaper
  unkeep <name>    hand it back to the reaper
  reap             remove once what is older than the lifetime
  reaper           sweep every 15 minutes
  serve            the web page on TESTBANK_UI_PORT

Anything else goes to the engine directly: docker exec TrialYard docker ...
`

func main() {
	if len(os.Args) < 2 {
		fmt.Fprint(os.Stderr, usage)
		os.Exit(2)
	}
	cfg, err := loadConfig()
	if err != nil {
		fail(err)
	}
	b := newBank(cfg)
	cmd, args := os.Args[1], os.Args[2:]

	switch cmd {
	case "run":
		spec, err := parseRun(args)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			fmt.Fprint(os.Stderr, usage)
			os.Exit(2)
		}
		p, err := b.Run(spec)
		if err != nil {
			fail(err)
		}
		fmt.Println(p.URL)
	case "ls":
		list, err := b.List()
		if err != nil {
			fail(err)
		}
		if len(args) > 0 && args[0] == "--json" {
			json.NewEncoder(os.Stdout).Encode(list)
			return
		}
		printList(list)
	case "rm", "restart", "keep", "unkeep":
		if len(args) != 1 {
			fmt.Fprint(os.Stderr, usage)
			os.Exit(2)
		}
		switch cmd {
		case "rm":
			err = b.Remove(args[0], "cli")
		case "restart":
			err = b.Restart(args[0], "cli")
		case "keep":
			err = b.Keep(args[0], true, "cli")
		case "unkeep":
			err = b.Keep(args[0], false, "cli")
		}
		if err != nil {
			fail(fmt.Errorf("%s: %w", args[0], err))
		}
	case "reap":
		if err := b.Reap(); err != nil {
			fail(err)
		}
	case "reaper":
		b.Reaper()
	case "serve":
		fail(b.Serve())
	case "help", "-h", "--help":
		fmt.Print(usage)
	default:
		fmt.Fprintf(os.Stderr, "unknown command %q\n\n%s", cmd, usage)
		os.Exit(2)
	}
}

func fail(err error) {
	fmt.Fprintln(os.Stderr, "testbank:", err)
	os.Exit(1)
}

func parseRun(args []string) (runSpec, error) {
	var spec runSpec
	var pos []string
	for i := 0; i < len(args); i++ {
		switch a := args[i]; {
		case a == "--":
			spec.Extra = args[i+1:]
			i = len(args)
		case a == "--keep":
			spec.Keep = true
		default:
			pos = append(pos, a)
		}
	}
	if len(pos) < 2 || len(pos) > 3 {
		return spec, fmt.Errorf("run needs a name, an image and at most a port")
	}
	spec.Name, spec.Image = pos[0], pos[1]
	if len(pos) == 3 {
		port, err := strconv.Atoi(pos[2])
		if err != nil || port < 1 || port > 65535 {
			return spec, fmt.Errorf("%q is not a port", pos[2])
		}
		spec.Port = port
	}
	return spec, nil
}

func printList(list []Preview) {
	now := time.Now()
	w := tabwriter.NewWriter(os.Stdout, 0, 0, 2, ' ', 0)
	fmt.Fprintln(w, "NAME\tSTATE\tAGE\tLEFT\tIMAGE\tURL")
	for _, p := range list {
		left := "kept"
		if p.Expires != nil {
			left = age(max(p.Expires.Sub(now), 0))
		}
		fmt.Fprintf(w, "%s\t%s\t%s\t%s\t%s\t%s\n", p.Name, p.State, age(now.Sub(p.Created)), left, p.Image, p.URL)
	}
	w.Flush()
}
