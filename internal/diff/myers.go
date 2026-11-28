// Package diff computes edit scripts between token sequences and texts.
package diff

/*
Edit says: replace a[A0:A1] with b[B0:B1]. Edits are returned in order and
never touch or overlap.
*/
type Edit struct {
	A0, A1, B0, B1 int
}

/*
maxD bounds the search depth of a single middle-snake search. Past it the
range is reported as one wholesale replacement. That keeps a total rewrite of
a large document from costing O(N*D) for an edit script nobody needs.
*/
const maxD = 4000

type differ struct {
	a, b       []string
	delA, insB []bool
	vf, vb     []int
}

// Slices returns the edits that turn a into b.
func Slices(a, b []string) []Edit {
	d := newDiffer(a, b)
	d.run(0, len(a), 0, len(b))
	return d.edits()
}

func newDiffer(a, b []string) *differ {
	size := 2*(len(a)+len(b)) + 4
	return &differ{
		a: a, b: b,
		delA: make([]bool, len(a)),
		insB: make([]bool, len(b)),
		vf:   make([]int, size),
		vb:   make([]int, size),
	}
}

type span struct{ a0, a1, b0, b1 int }

/*
run is linear-space Myers: find a point on an optimal path, then solve the two
halves. An explicit stack replaces the recursion.
*/
func (d *differ) run(a0, a1, b0, b1 int) {
	stack := []span{{a0, a1, b0, b1}}
	for len(stack) > 0 {
		s := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		s = d.trim(s)
		if s.a0 == s.a1 || s.b0 == s.b1 {
			d.mark(s)
			continue
		}
		x, y, ok := d.middle(s)
		if !ok {
			d.mark(s)
			continue
		}
		stack = append(stack, span{x, s.a1, y, s.b1}, span{s.a0, x, s.b0, y})
	}
}

func (d *differ) trim(s span) span {
	for s.a0 < s.a1 && s.b0 < s.b1 && d.a[s.a0] == d.b[s.b0] {
		s.a0++
		s.b0++
	}
	for s.a1 > s.a0 && s.b1 > s.b0 && d.a[s.a1-1] == d.b[s.b1-1] {
		s.a1--
		s.b1--
	}
	return s
}

func (d *differ) mark(s span) {
	for i := s.a0; i < s.a1; i++ {
		d.delA[i] = true
	}
	for j := s.b0; j < s.b1; j++ {
		d.insB[j] = true
	}
}

/*
middle searches forward from the start and backward from the end at the same
time and returns the point where the two searches meet. The span must be
trimmed and non-empty on both sides, which guarantees the point splits it into
two strictly smaller problems.
*/
func (d *differ) middle(s span) (int, int, bool) {
	n, m := s.a1-s.a0, s.b1-s.b0
	delta := n - m
	odd := delta&1 != 0
	limit := (n + m + 1) / 2
	off := limit + 1
	d.vf[off+1], d.vb[off+1] = 0, 0
	for depth := 0; depth <= limit; depth++ {
		if depth > maxD {
			return 0, 0, false
		}
		if x, y, ok := d.forward(s, depth, off, delta, odd); ok {
			return x, y, true
		}
		if x, y, ok := d.backward(s, depth, off, delta, odd); ok {
			return x, y, true
		}
	}
	return 0, 0, false
}

func step(v []int, off, k, depth int) int {
	if k == -depth || (k != depth && v[off+k-1] < v[off+k+1]) {
		return v[off+k+1]
	}
	return v[off+k-1] + 1
}

func (d *differ) forward(s span, depth, off, delta int, odd bool) (int, int, bool) {
	n, m := s.a1-s.a0, s.b1-s.b0
	for k := -depth; k <= depth; k += 2 {
		x := step(d.vf, off, k, depth)
		y := x - k
		for x < n && y < m && d.a[s.a0+x] == d.b[s.b0+y] {
			x++
			y++
		}
		d.vf[off+k] = x
		kb := delta - k
		if odd && kb >= -(depth-1) && kb <= depth-1 && x+d.vb[off+kb] >= n {
			return s.a0 + x, s.b0 + y, true
		}
	}
	return 0, 0, false
}

func (d *differ) backward(s span, depth, off, delta int, odd bool) (int, int, bool) {
	n, m := s.a1-s.a0, s.b1-s.b0
	for k := -depth; k <= depth; k += 2 {
		x := step(d.vb, off, k, depth)
		y := x - k
		for x < n && y < m && d.a[s.a1-1-x] == d.b[s.b1-1-y] {
			x++
			y++
		}
		d.vb[off+k] = x
		kf := delta - k
		if !odd && kf >= -depth && kf <= depth && x+d.vf[off+kf] >= n {
			return s.a1 - x, s.b1 - y, true
		}
	}
	return 0, 0, false
}

func (d *differ) edits() []Edit {
	var out []Edit
	i, j := 0, 0
	for i < len(d.a) || j < len(d.b) {
		if i < len(d.a) && j < len(d.b) && !d.delA[i] && !d.insB[j] {
			i++
			j++
			continue
		}
		e := Edit{A0: i, B0: j}
		for i < len(d.a) && d.delA[i] {
			i++
		}
		for j < len(d.b) && d.insB[j] {
			j++
		}
		e.A1, e.B1 = i, j
		out = append(out, e)
	}
	return out
}
