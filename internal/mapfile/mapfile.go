// Package mapfile reads and writes .tzod maps of the original game.
package mapfile

import (
	"encoding/binary"
	"errors"
	"fmt"
	"math"
	"slices"
)

// Type is the type of an attribute stored in a map.
type Type uint32

const (
	TypeInt    Type = 1
	TypeFloat  Type = 2
	TypeString Type = 3
)

// Chunk signatures, little-endian.
const (
	chunkHeaderOpen  = "hdr{"
	chunkAttr        = "attr"
	chunkHeaderClose = "}hdr"
	chunkClass       = "dfn:"
	chunkObject      = "obj:"
)

var errTruncated = errors.New("unexpected end of file")

// Value is one attribute. Text is kept as raw bytes: old maps use Windows-1251.
type Value struct {
	Type  Type
	Int   int32
	Float float32
	Text  string
}

type class struct {
	name  string
	props []property
}

type property struct {
	typ  Type
	name string
}

// Object is a single game object placed on the map.
type Object struct {
	class  *class
	values []Value
}

// Map is a parsed map file.
type Map struct {
	Attrs   map[string]Value
	Objects []Object
}

// Class returns the object class name, e.g. "wall_brick".
func (o Object) Class() string { return o.class.name }

func (o Object) lookup(name string, typ Type) (Value, bool) {
	i := slices.IndexFunc(o.class.props, func(p property) bool { return p.name == name && p.typ == typ })
	if i < 0 {
		return Value{}, false
	}
	return o.values[i], true
}

// Float returns a float attribute, or def when the object does not have it.
func (o Object) Float(name string, def float32) float32 {
	if v, ok := o.lookup(name, TypeFloat); ok {
		return v.Float
	}
	return def
}

// Int returns an integer attribute, or def when the object does not have it.
func (o Object) Int(name string, def int) int {
	if v, ok := o.lookup(name, TypeInt); ok {
		return int(v.Int)
	}
	return def
}

// String returns a string attribute, or "" when the object does not have it.
func (o Object) String(name string) string {
	v, _ := o.lookup(name, TypeString)
	return v.Text
}

// Int returns an integer attribute of the map itself.
func (m *Map) Int(name string) (int, bool) {
	v, ok := m.Attrs[name]
	return int(v.Int), ok && v.Type == TypeInt
}

// Parse decodes a map file.
func Parse(data []byte) (*Map, error) {
	r := &reader{data: data}
	m := &Map{Attrs: map[string]Value{}}

	if sig, _ := r.chunk(); sig != chunkHeaderOpen {
		return nil, errors.New("not a tzod map")
	}
	for r.err == nil {
		sig, size := r.chunk()
		if sig == chunkHeaderClose {
			break
		}
		if sig != chunkAttr {
			r.skip(size)
			continue
		}
		typ := Type(r.uint32())
		if typ < TypeInt || typ > TypeString {
			r.skip(size - 4)
			continue
		}
		name := r.string()
		m.Attrs[name] = r.value(typ)
	}

	var classes []*class
	for r.err == nil && r.pos < len(data) {
		sig, size := r.chunk()
		switch sig {
		case chunkClass:
			c, err := r.class()
			if err != nil {
				return nil, err
			}
			classes = append(classes, c)
		case chunkObject:
			i := r.uint32()
			if r.err != nil {
				break
			}
			if int64(i) >= int64(len(classes)) {
				return nil, fmt.Errorf("object %d: invalid class %d", len(m.Objects), i)
			}
			o := Object{class: classes[i], values: make([]Value, len(classes[i].props))}
			for j, p := range o.class.props {
				o.values[j] = r.value(p.typ)
			}
			m.Objects = append(m.Objects, o)
		default:
			r.skip(size)
		}
	}
	if r.err != nil {
		return nil, fmt.Errorf("offset %d: %w", r.pos, r.err)
	}
	return m, nil
}

// reader keeps the first error; every read after it returns zero values.
type reader struct {
	data []byte
	pos  int
	err  error
}

func (r *reader) take(n int) []byte {
	if r.err != nil {
		return nil
	}
	if n < 0 || n > len(r.data)-r.pos {
		r.err = errTruncated
		return nil
	}
	b := r.data[r.pos : r.pos+n]
	r.pos += n
	return b
}

func (r *reader) skip(n int) { r.take(n) }

func (r *reader) uint32() uint32 {
	if b := r.take(4); b != nil {
		return binary.LittleEndian.Uint32(b)
	}
	return 0
}

func (r *reader) string() string {
	b := r.take(2)
	if b == nil {
		return ""
	}
	return string(r.take(int(binary.LittleEndian.Uint16(b))))
}

func (r *reader) chunk() (sig string, size int) {
	sig = string(r.take(4))
	return sig, int(r.uint32())
}

func (r *reader) value(typ Type) Value {
	v := Value{Type: typ}
	switch typ {
	case TypeInt:
		v.Int = int32(r.uint32())
	case TypeFloat:
		v.Float = math.Float32frombits(r.uint32())
	case TypeString:
		v.Text = r.string()
	}
	return v
}

func (r *reader) class() (*class, error) {
	c := &class{name: r.string()}
	for n := r.uint32(); n > 0 && r.err == nil; n-- {
		p := property{typ: Type(r.uint32())}
		p.name = r.string()
		if r.err == nil && (p.typ < TypeInt || p.typ > TypeString) {
			return nil, fmt.Errorf("class %q: property %q has unknown type %d", c.name, p.name, p.typ)
		}
		c.props = append(c.props, p)
	}
	return c, nil
}
