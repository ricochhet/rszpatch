package main

import (
	"errors"
	"fmt"
	"slices"
)

type field struct {
	Name  string `json:"name"`
	Type  string `json:"type"`
	Class string `json:"original_type"` //nolint:tagliatelle // the dump spells it this way
	Size  int    `json:"size"`
	Align int    `json:"align"`
	Array bool   `json:"array"`
}

type instance struct {
	id       uint32
	external bool
}

// reader walks the instance data of one RSZ block.
type reader struct {
	block     []byte
	pos       int
	classes   map[uint32]class
	instances []instance
	self      int // instance being read
}

// take aligns, then returns the next n bytes. Padding must be zero.
func (r *reader) take(align, n int) ([]byte, error) {
	start := r.pos
	if align > 1 {
		start = (start + align - 1) / align * align
	}

	if n < 0 || start > len(r.block) || n > len(r.block)-start {
		return nil, errors.New("data ends early")
	}

	if slices.ContainsFunc(r.block[r.pos:start], func(b byte) bool { return b != 0 }) {
		return nil, errors.New("padding is not empty")
	}

	r.pos = start + n

	return r.block[start:r.pos], nil
}

func (r *reader) count() (int, error) {
	b, err := r.take(4, 4)
	if err != nil {
		return 0, err
	}

	return int(le.Uint32(b)), nil
}

// isA reports whether an instance is of the named class or derives from it.
func (r *reader) isA(n int, name string) bool {
	c := r.classes[r.instances[n].id]

	return c.name == name || slices.Contains(c.parents, name)
}

func (r *reader) value(f field) error {
	switch f.Type {
	case "String", "Resource":
		n, err := r.count()
		if err != nil {
			return err
		}

		_, err = r.take(1, n*2)

		return err
	}

	b, err := r.take(f.Align, f.Size)
	if err != nil {
		return err
	}

	switch f.Type {
	case "Bool":
		if b[0] > 1 {
			return errors.New("not a boolean")
		}
	case "Object", "UserData":
		// Objects refer to an earlier instance of the declared class.
		n := int(le.Uint32(b))
		if n >= r.self || (n > 0 && f.Class != "" && !r.isA(n, f.Class)) {
			return fmt.Errorf("instance %d is not a %s", n, f.Class)
		}
	}

	return nil
}

func (r *reader) field(f field) error {
	if !f.Array {
		return r.value(f)
	}

	n, err := r.count()
	if err != nil {
		return err
	}

	if n < 0 || n > len(r.block) {
		return errors.New("implausible array length")
	}

	for range n {
		if err := r.value(f); err != nil {
			return err
		}
	}

	return nil
}

// verify reads all stored data with the current class layouts. It fails unless
// every value is plausible and the data ends exactly at the end of the block.
func verify(block []byte, start int, instances []instance, classes map[uint32]class) error {
	r := &reader{block: block, pos: start, classes: classes, instances: instances}

	for n := 1; n < len(instances); n++ {
		if instances[n].external {
			continue
		}

		c, known := classes[instances[n].id]
		if !known {
			return fmt.Errorf("unknown class %08x", instances[n].id)
		}

		r.self = n

		for _, f := range c.fields {
			if err := r.field(f); err != nil {
				return fmt.Errorf("%s.%s: %w", c.name, f.Name, err)
			}
		}
	}

	if r.pos != len(block) {
		return fmt.Errorf("%d bytes are left over", len(block)-r.pos)
	}

	return nil
}
