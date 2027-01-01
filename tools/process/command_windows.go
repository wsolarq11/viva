package process

import (
	"fmt"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"

	"golang.org/x/sys/windows"
)

type nativeCommand struct {
	path, line, dir *uint16
	env             []uint16
}

func prepare(c Command) (nativeCommand, error) {
	if c.Path == "" {
		return nativeCommand{}, fmt.Errorf("process: empty executable path")
	}
	for _, s := range append(append([]string{c.Path, c.Dir}, c.Args...), c.Env...) {
		if strings.IndexByte(s, 0) >= 0 {
			return nativeCommand{}, fmt.Errorf("process: NUL in command")
		}
	}
	path := c.Path
	var err error
	if !strings.ContainsAny(path, `/\`) {
		path, err = exec.LookPath(path)
	} else if !filepath.IsAbs(path) {
		path = filepath.Join(c.Dir, path)
	}
	if err != nil {
		return nativeCommand{}, err
	}
	path, err = filepath.Abs(path)
	if err != nil {
		return nativeCommand{}, err
	}
	n := nativeCommand{}
	n.path, err = windows.UTF16PtrFromString(path)
	if err != nil {
		return n, err
	}
	n.line, err = windows.UTF16PtrFromString(windows.ComposeCommandLine(append([]string{path}, c.Args...)))
	if err != nil {
		return n, err
	}
	if c.Dir != "" {
		dir, pathErr := filepath.Abs(c.Dir)
		if pathErr != nil {
			return n, pathErr
		}
		n.dir, err = windows.UTF16PtrFromString(dir)
		if err != nil {
			return n, err
		}
	}
	n.env, err = environmentBlock(c.Env)
	return n, err
}

func environmentBlock(env []string) ([]uint16, error) {
	if env == nil {
		return nil, nil
	}
	values := make(map[string]string, len(env))
	for _, entry := range env {
		if len(entry) < 2 {
			return nil, fmt.Errorf("process: invalid environment entry %q", entry)
		}
		at := strings.IndexByte(entry[1:], '=') + 1
		if at < 1 {
			return nil, fmt.Errorf("process: invalid environment entry %q", entry)
		}
		values[strings.ToUpper(entry[:at])] = entry
	}
	keys := make([]string, 0, len(values))
	for key := range values {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	block := make([]uint16, 0)
	for _, key := range keys {
		units, err := windows.UTF16FromString(values[key])
		if err != nil {
			return nil, err
		}
		block = append(block, units...)
	}
	if len(block) == 0 {
		block = append(block, 0)
	}
	return append(block, 0), nil
}
