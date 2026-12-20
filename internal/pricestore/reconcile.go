package pricestore

// Reconcile annual log events by server revision and local append order.
// Confirmed prices remain available when an offline edit conflicts.
type cell struct {
	confirmed *Observation
	pending   *Observation
}

func (c cell) conflicted() bool {
	return c.pending != nil && c.confirmed != nil && !same(*c.pending, *c.confirmed) && (c.pending.Legacy || c.pending.BaseRevision != c.confirmed.Revision)
}
func (c cell) effective() *Observation {
	if c.pending != nil && !c.conflicted() {
		return c.pending
	}
	return c.confirmed
}
func foldCells(log []Observation) map[string]cell {
	out := map[string]cell{}
	edits := map[string]Observation{}
	for _, o := range log {
		c := out[o.key()]
		switch o.Origin {
		case OriginServer:
			if c.pending != nil && o.AckEditID != "" && c.pending.EditID != o.AckEditID {
				parent := c.pending.ParentEditID
				for parent != "" {
					ancestor, ok := edits[parent]
					if !ok {
						break
					}
					if parent == o.AckEditID {
						if c.pending.BaseRevision == ancestor.BaseRevision && (c.confirmed == nil || c.confirmed.Revision <= o.Revision) {
							c.pending.BaseRevision, c.pending.Legacy = o.Revision, false
						}
						break
					}
					parent = ancestor.ParentEditID
				}
			}
			if c.confirmed == nil || o.Revision >= c.confirmed.Revision {
				copy := o
				c.confirmed = &copy
			}
			if c.pending != nil && (o.AckEditID == c.pending.EditID && o.AckEditID != "" || c.confirmed != nil && same(*c.pending, *c.confirmed)) {
				c.pending = nil
			}
		case originDiscard:
			if c.pending != nil && c.pending.EditID == o.AckEditID {
				c.pending = nil
			}
		default:
			edits[o.EditID] = o
			copy := o
			c.pending = &copy
			if c.confirmed != nil && same(o, *c.confirmed) {
				c.pending = nil
			}
		}
		out[o.key()] = c
	}
	return out
}
