package compat_test

import (
	"errors"
	c "github.com/skosovsky/contexty"
	p "github.com/skosovsky/prompty"
)

// Deliberately handle only the text fixture used by the persistence test.
func bridge(ms []c.Message) ([]p.ChatMessage, error) {
	out := make([]p.ChatMessage, len(ms))
	for i, m := range ms {
		if len(m.Extensions) > 0 {
			return nil, errors.New("unsupported extensions")
		}
		out[i].Role = p.Role(m.Role)
		for _, part := range m.Parts {
			v, ok := part.(c.TextPart)
			if !ok {
				return nil, errors.New("unsupported part")
			}
			out[i].Content = append(out[i].Content, p.TextPart{Text: v.Text})
		}
	}
	return out, nil
}
