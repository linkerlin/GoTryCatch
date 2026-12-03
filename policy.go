package gotrycatch

// Policy is a reusable set of Run clauses. Build it once (for example with a
// shared HTTP error mapping) and execute it from every entry point; Run1
// infers the result type at each call site.
type Policy struct {
	clauses []Clause
}

// NewPolicy builds a policy from clauses. The chainable methods below are the
// idiomatic way to add rules; passing clauses here is equivalent.
func NewPolicy(clauses ...Clause) *Policy {
	p := &Policy{}
	for _, c := range clauses {
		p.add(c)
	}
	return p
}

func (p *Policy) add(c Clause) *Policy {
	if p == nil {
		return p
	}
	if c.run != nil || c.translate != nil || c.cleanup {
		p.clauses = append(p.clauses, c)
	}
	return p
}

// On adds an exact-type handler (same as the On clause).
func (p *Policy) On[E any](handler func(E)) *Policy { return p.add(On(handler)) }

// OnAs adds an errors.As handler (same as the OnAs clause).
func (p *Policy) OnAs[E error](handler func(E)) *Policy { return p.add(OnAs(handler)) }

// OnIs adds an errors.Is handler (same as the OnIs clause).
func (p *Policy) OnIs(target error, handler func(error)) *Policy {
	return p.add(OnIs(target, handler))
}

// Map adds an exact-type translating handler (same as the Map clause).
func (p *Policy) Map[E any](handler func(E) error) *Policy { return p.add(Map(handler)) }

// MapAs adds an errors.As translating handler (same as the MapAs clause).
func (p *Policy) MapAs[E error](handler func(E) error) *Policy { return p.add(MapAs(handler)) }

// MapIs adds an errors.Is translating handler (same as the MapIs clause).
func (p *Policy) MapIs(target error, handler func(error) error) *Policy {
	return p.add(MapIs(target, handler))
}

// Any adds the catch-all handler (same as the Any clause).
func (p *Policy) Any(handler func(interface{})) *Policy { return p.add(Any(handler)) }

// Cleanup adds a cleanup clause (same as the Cleanup clause).
func (p *Policy) Cleanup(fn func()) *Policy { return p.add(Cleanup(fn)) }

// Run executes fn under the policy and returns the unhandled error, if any.
func (p *Policy) Run(fn func()) error {
	if p == nil {
		return Run(fn)
	}
	return Run(fn, p.clauses...)
}

// Run1 executes fn under the policy and infers its result type at the call site.
func (p *Policy) Run1[T any](fn func() T) (T, error) {
	if p == nil {
		return Run1(fn)
	}
	return Run1(fn, p.clauses...)
}
