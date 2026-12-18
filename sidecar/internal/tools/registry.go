package tools

import "github.com/icodehq/icode-dive/sidecar/internal/model"

type Registry struct {
	order   []string
	items   map[string]Tool
	options DefinitionOptions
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

func (r *Registry) SetDefinitionOptions(opts DefinitionOptions) {
	if r != nil {
		r.options = opts
	}
}

func (r *Registry) DefinitionOptions() DefinitionOptions {
	if r == nil {
		return DefinitionOptions{}
	}
	return r.options
}

func (r *Registry) Definitions(opts ...DefinitionOptions) []model.ToolDefinition {
	if r == nil {
		return nil
	}
	option := r.options
	if len(opts) > 0 {
		option = opts[0]
	}
	defs := make([]model.ToolDefinition, 0, len(r.order))
	for _, name := range r.order {
		tool := r.items[name]
		description := tool.Description()
		schema := tool.InputSchema()
		if provider, ok := tool.(ToolOptionsProvider); ok {
			description = provider.DescriptionWithOptions(option)
			schema = provider.InputSchemaWithOptions(option)
		}
		defs = append(defs, model.ToolDefinition{
			Name:        tool.Name(),
			Description: description,
			InputSchema: schema,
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
