package salvage

import (
	"math"
	"strconv"
)

// The values of a PDF: nil, bool, float64, text, name, ref, list and dict.
type (
	name string // without the slash
	text string // the bytes of a string, not decoded
	ref  struct{ num, gen int }
	list []any
	dict map[name]any
	word string // an operator, or anything else that stands bare
)

const (
	deepest  = 32      // nested lists and dictionaries
	maxNodes = 3 << 20 // values parsed for one file
	maxWord  = 128
)

// parser reads values from bytes. Every step moves forward, nesting is
// limited, and all values of a file share one budget.
type parser struct {
	b     []byte
	i     int
	nodes *int
}

func space(c byte) bool {
	return c == ' ' || c == '\n' || c == '\r' || c == '\t' || c == 0 || c == '\f'
}

func delimiter(c byte) bool {
	switch c {
	case '(', ')', '<', '>', '[', ']', '{', '}', '/', '%':
		return true
	}
	return false
}

func (p *parser) blank() {
	for p.i < len(p.b) {
		switch c := p.b[p.i]; {
		case space(c):
			p.i++
		case c == '%':
			for p.i < len(p.b) && p.b[p.i] != '\n' && p.b[p.i] != '\r' {
				p.i++
			}
		default:
			return
		}
	}
}

// next returns one value. ok is false at the end and wherever the bytes make
// no sense; the caller decides whether to go on behind them.
func (p *parser) next(depth int) (v any, ok bool) {
	p.blank()
	if p.i >= len(p.b) || depth > deepest {
		return nil, false
	}
	if *p.nodes--; *p.nodes < 0 {
		return nil, false
	}
	switch c := p.b[p.i]; {
	case c == '/':
		p.i++
		return p.name(), true
	case c == '(':
		return p.literal()
	case c == '<':
		if p.i+1 < len(p.b) && p.b[p.i+1] == '<' {
			p.i += 2
			return p.dict(depth)
		}
		return p.hex()
	case c == '[':
		p.i++
		var out list
		for {
			p.blank()
			if p.i < len(p.b) && p.b[p.i] == ']' {
				p.i++
				return out, true
			}
			v, ok := p.operand(depth + 1)
			if !ok {
				return out, false
			}
			out = append(out, v)
		}
	case delimiter(c):
		p.i++
		return nil, false
	}
	start := p.i
	for p.i < len(p.b) && !space(p.b[p.i]) && !delimiter(p.b[p.i]) {
		p.i++
	}
	w := string(p.b[start:min(p.i, start+maxWord)])
	switch w {
	case "true", "false":
		return w == "true", true
	case "null":
		return nil, true
	}
	if n, ok := number(w); ok {
		return n, true
	}
	return word(w), true
}

func number(w string) (float64, bool) {
	if w == "" || w[0] != '+' && w[0] != '-' && w[0] != '.' && (w[0] < '0' || w[0] > '9') {
		return 0, false
	}
	n, err := strconv.ParseFloat(w, 64)
	return n, err == nil && !math.IsInf(n, 0) && !math.IsNaN(n)
}

// operand is a value inside a list or dictionary, where "1 0 R" is one value
// and bare words are an error.
func (p *parser) operand(depth int) (any, bool) {
	v, ok := p.next(depth)
	if !ok {
		return nil, false
	}
	if _, bare := v.(word); bare {
		return nil, false
	}
	if num, whole := integer(v); whole && num >= 0 {
		back := p.i
		if gen, ok := p.digits(); ok {
			p.blank()
			if p.i < len(p.b) && p.b[p.i] == 'R' && (p.i+1 == len(p.b) || space(p.b[p.i+1]) || delimiter(p.b[p.i+1])) {
				p.i++
				return ref{num, gen}, true
			}
		}
		p.i = back
	}
	return v, true
}

// digits reads a short unsigned number, or nothing.
func (p *parser) digits() (int, bool) {
	p.blank()
	n, start := 0, p.i
	for p.i < len(p.b) && p.b[p.i] >= '0' && p.b[p.i] <= '9' && p.i-start < 10 {
		n = n*10 + int(p.b[p.i]-'0')
		p.i++
	}
	return n, p.i > start
}

func integer(v any) (int, bool) {
	f, ok := v.(float64)
	if !ok || f != math.Trunc(f) || math.Abs(f) > 1<<40 {
		return 0, false
	}
	return int(f), true
}

func (p *parser) dict(depth int) (any, bool) {
	out := dict{}
	for {
		p.blank()
		if p.i >= len(p.b) {
			return out, false
		}
		if p.b[p.i] == '>' {
			if p.i++; p.i < len(p.b) && p.b[p.i] == '>' {
				p.i++
				return out, true
			}
			return out, false
		}
		if p.b[p.i] != '/' {
			return out, false
		}
		p.i++
		key := p.name()
		v, ok := p.operand(depth + 1)
		if !ok {
			return out, false
		}
		out[key] = v
	}
}

func (p *parser) name() name {
	var out []byte
	for p.i < len(p.b) && !space(p.b[p.i]) && !delimiter(p.b[p.i]) {
		c := p.b[p.i]
		if c == '#' && p.i+2 < len(p.b) {
			if a, b := nibble(p.b[p.i+1]), nibble(p.b[p.i+2]); a >= 0 && b >= 0 {
				c = byte(a<<4 | b)
				p.i += 2
			}
		}
		if len(out) < maxWord {
			out = append(out, c)
		}
		p.i++
	}
	return name(out)
}

func nibble(c byte) int {
	switch {
	case c >= '0' && c <= '9':
		return int(c - '0')
	case c >= 'a' && c <= 'f':
		return int(c-'a') + 10
	case c >= 'A' && c <= 'F':
		return int(c-'A') + 10
	}
	return -1
}

func (p *parser) hex() (any, bool) {
	p.i++
	var out []byte
	high := -1
	for p.i < len(p.b) {
		c := p.b[p.i]
		p.i++
		if c == '>' {
			if high >= 0 {
				out = append(out, byte(high<<4))
			}
			return text(out), true
		}
		n := nibble(c)
		switch {
		case n < 0 && space(c):
		case n < 0:
			return nil, false
		case high < 0:
			high = n
		default:
			out, high = append(out, byte(high<<4|n)), -1
		}
	}
	return nil, false
}

func (p *parser) literal() (any, bool) {
	p.i++
	var out []byte
	open := 1
	for p.i < len(p.b) {
		c := p.b[p.i]
		p.i++
		switch c {
		case '(':
			open++
		case ')':
			if open--; open == 0 {
				return text(out), true
			}
		case '\\':
			if p.i >= len(p.b) {
				return nil, false
			}
			c = p.b[p.i]
			p.i++
			switch c {
			case 'n':
				c = '\n'
			case 'r':
				c = '\r'
			case 't':
				c = '\t'
			case 'b':
				c = '\b'
			case 'f':
				c = '\f'
			case '\r':
				if p.i < len(p.b) && p.b[p.i] == '\n' {
					p.i++
				}
				continue
			case '\n':
				continue
			case '0', '1', '2', '3', '4', '5', '6', '7':
				n := int(c - '0')
				for k := 0; k < 2 && p.i < len(p.b) && p.b[p.i] >= '0' && p.b[p.i] <= '7'; k++ {
					n = n*8 + int(p.b[p.i]-'0')
					p.i++
				}
				c = byte(n)
			}
		}
		out = append(out, c)
	}
	return nil, false
}
