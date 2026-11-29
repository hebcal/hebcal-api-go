package jsutil

import (
	"bytes"
	"encoding/json"
)

// KV is one member of an OrderedObj.
type KV struct {
	Key string
	Val interface{}
}

// OrderedObj marshals to a JSON object preserving insertion order. Several
// responses (the zmanim ALL_TIMES ordering, the classic-API item objects, the
// /geo location) depend on a specific key order, which a Go map cannot hold.
type OrderedObj []KV

// MarshalJSON implements json.Marshaler.
func (o OrderedObj) MarshalJSON() ([]byte, error) {
	var buf bytes.Buffer
	buf.WriteByte('{')
	for i, kv := range o {
		if i > 0 {
			buf.WriteByte(',')
		}
		k, err := marshal(kv.Key)
		if err != nil {
			return nil, err
		}
		buf.Write(k)
		buf.WriteByte(':')
		v, err := marshal(kv.Val)
		if err != nil {
			return nil, err
		}
		buf.Write(v)
	}
	buf.WriteByte('}')
	return buf.Bytes(), nil
}

// Marshal marshals without HTML escaping and without a trailing newline,
// matching JSON.stringify.
func Marshal(v interface{}) []byte {
	b, err := marshal(v)
	if err != nil {
		panic(err)
	}
	return b
}

// marshal is Marshal returning its error. OrderedObj's members go through it
// too: json.Marshal would escape <, > and & inside them ("\u0026"), which
// the outer encoder's SetEscapeHTML(false) cannot undo.
func marshal(v interface{}) ([]byte, error) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		return nil, err
	}
	return bytes.TrimSuffix(buf.Bytes(), []byte{'\n'}), nil
}
