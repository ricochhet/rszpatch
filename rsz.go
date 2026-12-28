package main

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"slices"
	"strconv"
)

var le = binary.LittleEndian

type class struct {
	name    string
	crc     uint32
	fields  []field
	parents []string
}

type change struct {
	name     string
	from, to uint32
}

// loadClasses reads an RSZ dump such as rszmhwilds.json, keyed by type ID.
func loadClasses(path string) (map[uint32]class, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("reading class dump: %w", err)
	}

	var raw map[string]struct {
		Name   string  `json:"name"`
		CRC    string  `json:"crc"`
		Fields []field `json:"fields"`
		Parent string  `json:"parent"`
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		return nil, fmt.Errorf("parsing %s: %w", path, err)
	}

	direct := make(map[string]string, len(raw))
	for _, v := range raw {
		direct[v.Name] = v.Parent
	}

	parents := make(map[string][]string, len(raw))
	for name := range direct {
		for p := direct[name]; p != "" && len(parents[name]) < 32; p = direct[p] {
			parents[name] = append(parents[name], p)
		}
	}

	out := make(map[uint32]class, len(raw))

	for key, v := range raw {
		id, idErr := strconv.ParseUint(key, 16, 32)

		crc, crcErr := strconv.ParseUint(v.CRC, 16, 32)
		if idErr == nil && crcErr == nil {
			out[uint32(id)] = class{v.Name, uint32(crc), v.Fields, parents[v.Name]}
		}
	}

	if len(out) == 0 {
		return nil, fmt.Errorf("%s holds no classes", path)
	}

	return out, nil
}

// table returns count entries of size bytes at an offset inside block.
func table(block []byte, offset uint64, count, size int) ([]byte, error) {
	if offset > uint64(len(block)) || count < 0 || count > (len(block)-int(offset))/size {
		return nil, errors.New("damaged RSZ table")
	}

	return block[offset : int(offset)+count*size], nil
}

// patch updates the CRCs in data in place. Classes it cannot safely patch are
// returned as problems.
func patch(
	data []byte,
	classes map[uint32]class,
	stored bool,
) (changes []change, problems []string, err error) {
	found := false

	for at := 0; ; at += 4 {
		i := bytes.Index(data[at:], []byte("RSZ\x00"))
		if i < 0 {
			break
		}

		at += i

		block := data[at:]
		if len(block) < 48 || le.Uint32(block[4:]) != 16 {
			continue
		}

		instances, err := table(block, le.Uint64(block[24:]), int(le.Uint32(block[12:])), 8)
		if err != nil {
			return nil, nil, err
		}

		refs, err := table(block, le.Uint64(block[40:]), int(le.Uint32(block[16:])), 16)
		if err != nil {
			return nil, nil, err
		}

		list := make([]instance, len(instances)/8)
		for n := range list {
			list[n].id = le.Uint32(instances[n*8:])
		}

		// Instances listed here live in another file.
		for ; len(refs) > 0; refs = refs[16:] {
			if n := int(le.Uint32(refs)); n >= 0 && n < len(list) {
				list[n].external = true
			}
		}

		found = true
		c, p := patchBlock(block, instances, list, classes, stored)
		changes, problems = append(changes, c...), append(problems, p...)
	}

	if !found {
		return nil, nil, errors.New("no version 16 RSZ data found")
	}

	slices.Sort(problems)

	return changes, slices.Compact(problems), nil
}

// patchBlock updates the CRCs of one RSZ block. CRCs of stored data change only
// if stored is set and the data passes verify.
func patchBlock(block, table []byte, list []instance, classes map[uint32]class, stored bool) (
	changes []change, problems []string,
) {
	start := le.Uint64(block[32:])

	var layout error
	if stored {
		layout = errors.New("bad data offset")
		if start <= uint64(len(block)) {
			layout = verify(block, int(start), list, classes)
		}
	}

	// Instance 0 is always empty.
	for n := 1; n < len(list); n++ {
		entry := table[n*8:]
		crc := le.Uint32(entry[4:])

		c, known := classes[list[n].id]

		switch {
		case !known:
			problems = append(problems, fmt.Sprintf("unknown class %08x", list[n].id))
			continue
		case c.crc == crc:
			continue
		case !list[n].external && !stored:
			problems = append(
				problems,
				c.name+" has stored data in a different version (try -data)",
			)

			continue
		case !list[n].external && layout != nil:
			problems = append(problems, c.name+" does not fit the current layout: "+layout.Error())
			continue
		}

		le.PutUint32(entry[4:], c.crc)
		changes = append(changes, change{c.name, crc, c.crc})
	}

	return changes, problems
}
