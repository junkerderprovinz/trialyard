package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"strings"
	"time"
)

type containerInfo struct {
	ID      string    `json:"Id"`
	Name    string    `json:"Name"`
	Created time.Time `json:"Created"`
	Image   string    `json:"Image"`
	State   struct {
		Status string `json:"Status"`
	} `json:"State"`
	Config struct {
		Image  string            `json:"Image"`
		Labels map[string]string `json:"Labels"`
	} `json:"Config"`
	Mounts []struct {
		Type string `json:"Type"`
		Name string `json:"Name"`
	} `json:"Mounts"`
}

func (c containerInfo) name() string { return strings.TrimPrefix(c.Name, "/") }

type imageInfo struct {
	ID       string    `json:"Id"`
	RepoTags []string  `json:"RepoTags"`
	Created  time.Time `json:"Created"`
	Metadata struct {
		LastTagTime time.Time `json:"LastTagTime"`
	} `json:"Metadata"`
	Config struct {
		Labels       map[string]string   `json:"Labels"`
		ExposedPorts map[string]struct{} `json:"ExposedPorts"`
	} `json:"Config"`
}

type volumeInfo struct {
	Name      string            `json:"Name"`
	CreatedAt time.Time         `json:"CreatedAt"`
	Labels    map[string]string `json:"Labels"`
}

// docker runs the CLI against the bank's own engine and returns its output,
// with the CLI's own complaint as the error.
func docker(args ...string) ([]byte, error) {
	cmd := exec.Command("docker", args...)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		if msg := strings.TrimSpace(stderr.String()); msg != "" {
			return out, errors.New(msg)
		}
	}
	return out, err
}

// dockerLoud is docker with its progress on the terminal, for a pull.
func dockerLoud(args ...string) error {
	cmd := exec.Command("docker", args...)
	cmd.Stdout = os.Stderr
	cmd.Stderr = os.Stderr
	return cmd.Run()
}

func ids(args ...string) ([]string, error) {
	out, err := docker(args...)
	if err != nil {
		return nil, err
	}
	return strings.Fields(string(out)), nil
}

// inspect reads what docker prints even when it fails, since one object that
// vanished between the listing and the inspect fails the whole call.
func inspect[T any](kind string, names []string) ([]T, error) {
	if len(names) == 0 {
		return nil, nil
	}
	out, err := docker(append([]string{kind, "inspect"}, names...)...)
	var list []T
	if jerr := json.Unmarshal(out, &list); jerr != nil {
		if err != nil {
			return nil, err
		}
		return nil, jerr
	}
	return list, nil
}

func containers() ([]containerInfo, error) {
	all, err := ids("ps", "-aq", "--no-trunc")
	if err != nil {
		return nil, err
	}
	return inspect[containerInfo]("container", all)
}

func images() ([]imageInfo, error) {
	all, err := ids("image", "ls", "-aq", "--no-trunc")
	if err != nil {
		return nil, err
	}
	return inspect[imageInfo]("image", unique(all))
}

func volumes() ([]volumeInfo, error) {
	all, err := ids("volume", "ls", "-q")
	if err != nil {
		return nil, err
	}
	return inspect[volumeInfo]("volume", all)
}

func unique(list []string) []string {
	seen := map[string]bool{}
	var out []string
	for _, s := range list {
		if !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
	}
	return out
}
