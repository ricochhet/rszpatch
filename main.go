// Command rszpatch updates stale class CRCs in RE Engine user, pfb and scn files.
//
// References to other files carry a CRC but no data, and are always patched.
// A stale CRC on stored data means the layout may differ. It is only patched
// with -data, and only if the data still fits the current layout.
package main

import (
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

var target = regexp.MustCompile(`(?i)[._](user|pfb|scn)\.\d+$`)

type options struct {
	rsz, out             string
	inPlace, dry, stored bool
}

func main() {
	var o options

	flag.StringVar(&o.rsz, "rsz", "rszmhwilds.json", "class dump matching your game version")
	flag.StringVar(&o.out, "o", "patched", "output folder")
	flag.BoolVar(&o.inPlace, "inplace", false, "replace the inputs, keeping .bak copies")
	flag.BoolVar(&o.stored, "data", false, "also patch stored data that fits the current layout")
	flag.BoolVar(&o.dry, "n", false, "only report, write nothing")

	flag.Usage = func() {
		fmt.Fprintln(os.Stderr, "usage: rszpatch [flags] <file or folder>...")
		flag.PrintDefaults()
	}

	flag.Parse()

	if flag.NArg() == 0 {
		flag.Usage()
		os.Exit(2)
	}

	if err := run(flag.Args(), o); err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
}

func run(args []string, o options) error {
	classes, err := loadClasses(o.rsz)
	if err != nil {
		return err
	}

	failed := 0

	for _, arg := range args {
		err := filepath.WalkDir(arg, func(path string, e fs.DirEntry, err error) error {
			if err != nil || e.IsDir() || (path != arg && !target.MatchString(path)) {
				return err
			}

			rel := filepath.Base(path)
			if path != arg {
				if rel, err = filepath.Rel(arg, path); err != nil {
					return err
				}
			}

			if err := handle(path, filepath.Join(o.out, rel), classes, o); err != nil {
				failed++

				fmt.Printf("%s: %v\n", path, err)
			}

			return nil
		})
		if err != nil {
			return err
		}
	}

	if failed > 0 {
		return fmt.Errorf("%d files need attention", failed)
	}

	return nil
}

// handle patches one file. It returns an error if something is left unfixed.
func handle(path, dst string, classes map[uint32]class, o options) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}

	changes, problems, err := patch(data, classes, o.stored)
	if err != nil {
		return err
	}

	for _, c := range changes {
		fmt.Printf("%s: %s CRC %d -> %d\n", path, c.name, c.from, c.to)
	}

	if len(changes) > 0 && !o.dry {
		if err := write(path, dst, data, o); err != nil {
			return err
		}
	}

	if len(problems) > 0 {
		return errors.New("not patched: " + strings.Join(problems, "; "))
	}

	return nil
}

func write(path, dst string, data []byte, o options) error {
	if o.inPlace {
		if err := backup(path); err != nil {
			return err
		}

		dst = path
	}

	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}

	return os.WriteFile(dst, data, 0o644)
}

// backup copies a file to <name>.bak without overwriting an earlier backup.
func backup(path string) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}

	f, err := os.OpenFile(path+".bak", os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		return err
	}

	_, err = f.Write(data)

	return errors.Join(err, f.Close())
}
