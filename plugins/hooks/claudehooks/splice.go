package claudehooks

type cutInfo struct {
	shape string
	lead  string
	body  string
	tail  string
}

const (
	shapeOnly = "only"
	shapeMid  = "mid"
	shapeLast = "last"
)

func (d *doc) cut(c *node, i int) ([]byte, cutInfo) {
	n := c.count()
	it := c.item(i)
	body := string(d.data[it.s:it.e])
	switch {
	case n == 1:
		open, closer := c.start+1, c.end-1
		return d.splice(open, closer, ""), cutInfo{shapeOnly, string(d.data[open:it.s]), body, string(d.data[it.e:closer])}
	case i < n-1:
		next := c.item(i + 1)
		return d.splice(it.s, next.s, ""), cutInfo{shape: shapeMid, body: body, tail: string(d.data[it.e:next.s])}
	}
	prev := c.item(i - 1)
	return d.splice(prev.e, it.e, ""), cutInfo{shape: shapeLast, lead: string(d.data[prev.e:it.s]), body: body}
}

func (d *doc) insert(c *node, i int, text string, hint *cutInfo) []byte {
	n := c.count()
	i = max(0, min(i, n))
	shape := shapeMid
	switch {
	case n == 0:
		shape = shapeOnly
	case i == n:
		shape = shapeLast
	}
	if hint != nil && hint.shape == shape && hint.body == text {
		switch shape {
		case shapeOnly:
			return d.splice(c.start+1, c.end-1, hint.lead+text+hint.tail)
		case shapeMid:
			s := c.item(i).s
			return d.splice(s, s, text+hint.tail)
		}
		e := c.item(n - 1).e
		return d.splice(e, e, hint.lead+text)
	}
	switch shape {
	case shapeOnly:
		if !d.st.multiline {
			return d.splice(c.start+1, c.end-1, text)
		}
		ind := d.lineIndent(c.start)
		return d.splice(c.start+1, c.end-1, d.st.eol+d.itemIndent(c)+text+d.st.eol+ind)
	case shapeMid:
		s := c.item(i).s
		return d.splice(s, s, text+","+d.wsBefore(s))
	}
	last := c.item(n - 1)
	return d.splice(last.e, last.e, ","+d.wsBefore(last.s)+text)
}
