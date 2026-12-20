// Package catalog stands in for a downstream dependency owned by another team.
package catalog

// Query cannot gain a method from the calling package.
type Query struct {
	Domain string            `json:"domain"`
	Limit  *int              `json:"limit,omitempty"`
	Tags   []string          `json:"tags,omitempty"`
	Labels map[string]string `json:"labels,omitempty"`
}
