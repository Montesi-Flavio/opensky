package tools

import "github.com/icodehq/icode-dive/sidecar/internal/model"

type Registry struct {
	order []string
	items map[string]Tool
}

func NewRegistry(items ...Tool) *Registry {
	r := &Registry{items: make(map[string]Tool)}
	for _, item := range items {
		if item == nil {
			continue
		}
		name := item.Name()
		if _, exists := r.items[name]; !exists {
			r.order = append(r.order, name)
		}
		r.items[name] = item
	}
	return r
}

func (r *Registry) Get(name string) (Tool, bool) {
	if r == nil {
		return nil, false
	}
	tool, ok := r.items[name]
	return tool, ok
}

func (r *Registry) Definitions() []model.ToolDefinition {
	if r == nil {
		return nil
	}
	defs := make([]model.ToolDefinition, 0, len(r.order))
	for _, name := range r.order {
		tool := r.items[name]
		defs = append(defs, model.ToolDefinition{
			Name:        tool.Name(),
			Description: tool.Description(),
			InputSchema: tool.InputSchema(),
		})
	}
	return defs
}

func (r *Registry) Names() []string {
	if r == nil {
		return nil
	}
	return append([]string(nil), r.order...)
}
