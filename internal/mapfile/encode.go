package mapfile

import (
	"encoding/binary"
	"fmt"
	"maps"
	"math"
	"slices"
	"strings"
)

// Constructors of values.

func Int(x int) Value       { return Value{Type: TypeInt, Int: int32(x)} }
func Float(x float32) Value { return Value{Type: TypeFloat, Float: x} }
func Text(s string) Value   { return Value{Type: TypeString, Text: s} }

// NewObject returns an object without properties.
func NewObject(name string) Object {
	c := &class{name: name}
	return Object{class: c}
}

// Get returns a property of any type.
func (o Object) Get(name string) (Value, bool) {
	i := slices.IndexFunc(o.class.props, func(p property) bool { return p.name == name })
	if i < 0 {
		return Value{}, false
	}
	return o.values[i], true
}

// With returns a copy of the object with a property changed or added. The
// object itself stays the same.
func (o Object) With(name string, v Value) Object {
	i := slices.IndexFunc(o.class.props, func(p property) bool { return p.name == name })
	if i >= 0 && o.class.props[i].typ == v.Type {
		o.values = slices.Clone(o.values)
		o.values[i] = v
		return o
	}
	// Other objects share the class, so it cannot be changed.
	c := &class{name: o.class.name, props: slices.Clone(o.class.props)}
	o.values = slices.Clone(o.values)
	if i >= 0 {
		c.props[i].typ, o.values[i] = v.Type, v
	} else {
		c.props, o.values = append(c.props, property{typ: v.Type, name: name}), append(o.values, v)
	}
	o.class = c
	return o
}

// Equal reports whether the objects are written in the same way.
func (o Object) Equal(other Object) bool {
	return o.class.name == other.class.name && slices.Equal(o.class.props, other.class.props) && slices.Equal(o.values, other.values)
}

// Encode returns the contents of a map file, which the original game can read
// too.
func (m *Map) Encode() ([]byte, error) {
	w := &writer{}
	w.chunk(chunkHeaderOpen, 0)()
	// The original writes attributes by types and then by names.
	for _, typ := range []Type{TypeInt, TypeFloat, TypeString} {
		for _, name := range slices.Sorted(maps.Keys(m.Attrs)) {
			v := m.Attrs[name]
			if v.Type != typ {
				continue
			}
			end := w.chunk(chunkAttr, 4)
			w.uint32(uint32(typ))
			w.string(name)
			w.value(v)
			end()
		}
	}
	w.chunk(chunkHeaderClose, 0)()

	classes := map[string]uint32{}
	for _, o := range m.Objects {
		key := o.class.key()
		i, ok := classes[key]
		if !ok {
			i = uint32(len(classes))
			classes[key] = i
			end := w.chunk(chunkClass, 4)
			w.string(o.class.name)
			w.uint32(uint32(len(o.class.props)))
			for _, p := range o.class.props {
				w.uint32(uint32(p.typ))
				w.string(p.name)
			}
			end()
		}
		end := w.chunk(chunkObject, 0)
		w.uint32(i)
		for _, v := range o.values {
			w.value(v)
		}
		end()
	}
	return w.data, w.err
}

// key is the same for classes with the same definition.
func (c *class) key() string {
	var b strings.Builder
	fmt.Fprintf(&b, "%q", c.name)
	for _, p := range c.props {
		fmt.Fprintf(&b, " %d %q", p.typ, p.name)
	}
	return b.String()
}

// writer keeps the first error.
type writer struct {
	data []byte
	err  error
}

func (w *writer) uint32(x uint32) { w.data = binary.LittleEndian.AppendUint32(w.data, x) }

func (w *writer) string(s string) {
	if len(s) > math.MaxUint16 && w.err == nil {
		w.err = fmt.Errorf("a text of %d bytes is too long for a map", len(s))
	}
	w.data = binary.LittleEndian.AppendUint16(w.data, uint16(len(s)))
	w.data = append(w.data, s...)
}

// chunk begins a chunk. Call the result at its end to write the size. The
// original counts some chunks without the first number, whose size is given.
func (w *writer) chunk(sig string, without int) (end func()) {
	w.data = append(w.data, sig...)
	w.uint32(0)
	start := len(w.data)
	return func() {
		if size := len(w.data) - start; size > 0 {
			binary.LittleEndian.PutUint32(w.data[start-4:], uint32(size-without))
		}
	}
}

func (w *writer) value(v Value) {
	switch v.Type {
	case TypeInt:
		w.uint32(uint32(v.Int))
	case TypeFloat:
		w.uint32(math.Float32bits(v.Float))
	case TypeString:
		w.string(v.Text)
	}
}
