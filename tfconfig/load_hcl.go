// Copyright IBM Corp. 2018, 2025
// SPDX-License-Identifier: MPL-2.0

package tfconfig

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/hashicorp/hcl/v2/hclsyntax"

	"github.com/hashicorp/hcl/v2"
	"github.com/hashicorp/hcl/v2/gohcl"
	"github.com/hashicorp/hcl/v2/hclparse"
	ctyjson "github.com/zclconf/go-cty/cty/json"
)

func loadModule(fs FS, dir string) (*Module, Diagnostics) {
	mod := NewModule(dir)
	primaryPaths, diags := dirFiles(fs, dir)

	parser := hclparse.NewParser()

	for _, filename := range primaryPaths {
		var file *hcl.File
		var fileDiags hcl.Diagnostics

		b, err := fs.ReadFile(filename)
		if err != nil {
			diags = append(diags, &hcl.Diagnostic{
				Severity: hcl.DiagError,
				Summary:  "Failed to read file",
				Detail:   fmt.Sprintf("The configuration file %q could not be read.", filename),
			})
			continue
		}
		if strings.HasSuffix(filename, ".json") {
			file, fileDiags = parser.ParseJSON(b, filename)
		} else {
			file, fileDiags = parser.ParseHCL(b, filename)
		}
		diags = append(diags, fileDiags...)
		if file == nil {
			continue
		}

		contentDiags := LoadModuleFromFile(file, mod)
		diags = append(diags, contentDiags...)
	}

	return mod, diagnosticsHCL(diags)
}

func LoadStack(dir string) (*Stack, Diagnostics) {
	stack := NewStack(dir)
	parser := hclparse.NewParser()
	fs := NewOsFs()

	primaryPaths, diags := dirFiles(fs, dir)
	for _, filename := range primaryPaths {
		var file *hcl.File
		var fileDiags hcl.Diagnostics

		b, err := fs.ReadFile(filename)
		if err != nil {
			diags = append(diags, &hcl.Diagnostic{
				Severity: hcl.DiagError,
				Summary:  "Failed to read file",
				Detail:   fmt.Sprintf("The configuration file %q could not be read.", filename),
			})
			continue
		}
		file, fileDiags = parser.ParseHCL(b, filename)

		diags = append(diags, fileDiags...)
		if file == nil {
			continue
		}

		contentDiags := loadStackFromFile(file, stack)
		diags = append(diags, contentDiags...)
	}

	return stack, diagnosticsHCL(diags)
}

func loadStackFromFile(file *hcl.File, stack *Stack) hcl.Diagnostics {
	var diags hcl.Diagnostics
	content, _, contentDiags := file.Body.PartialContent(stackSchema)
	diags = append(diags, contentDiags...)

	for _, block := range content.Blocks {
		switch block.Type {

		case "variable":
			content, _, contentDiags := block.Body.PartialContent(variableSchema)
			diags = append(diags, contentDiags...)

			name := block.Labels[0]
			v := &Variable{
				Name: name,
				Pos:  sourcePosHCL(block.DefRange),
			}

			stack.Variables[name] = v

			if attr, defined := content.Attributes["type"]; defined {
				var typeExpr string
				var typeExprAsStr string
				// Older versions of HCL expected the type
				// to be a string containing a keyword, so we'll need to
				// handle that as a special case first for backward compatibility.
				valDiags := gohcl.DecodeExpression(attr.Expr, nil, &typeExprAsStr)
				if !valDiags.HasErrors() {
					typeExpr = typeExprAsStr
				} else {
					// Since HCL may evolve its type expression syntax in
					// future versions, we don't want to be overly-strict in how
					// we handle it here, and so we'll instead just take the raw
					// source provided by the user, using the source location
					// information in the expression object
					rng := attr.Expr.Range()
					typeExpr = string(rng.SliceBytes(file.Bytes))
				}
				v.Type = typeExpr
			}

			if attr, defined := content.Attributes["description"]; defined {
				var description string
				valDiags := gohcl.DecodeExpression(attr.Expr, nil, &description)
				diags = append(diags, valDiags...)
				v.Description = description
			}

			if attr, defined := content.Attributes["default"]; defined {
				val, valDiags := attr.Expr.Value(nil)
				diags = append(diags, valDiags...)
				if val.IsWhollyKnown() { // should only be false if there are errors in the input
					valJSON, err := ctyjson.Marshal(val, val.Type())
					if err != nil {
						// Should never happen, since all possible known
						// values have a JSON mapping.
						panic(fmt.Errorf("failed to serialize default value as JSON: %s", err))
					}
					var def interface{}
					err = json.Unmarshal(valJSON, &def)
					if err != nil {
						// Again should never happen, because valJSON is
						// guaranteed valid by ctyjson.Marshal.
						panic(fmt.Errorf("failed to re-parse default value from JSON: %s", err))
					}
					v.Default = def
				}
			} else {
				v.Required = true
			}

		case "output":

			content, _, contentDiags := block.Body.PartialContent(outputSchema)
			diags = append(diags, contentDiags...)

			name := block.Labels[0]
			o := &Output{
				Name: name,
				Pos:  sourcePosHCL(block.DefRange),
			}

			stack.Outputs[name] = o

			if attr, defined := content.Attributes["description"]; defined {
				var description string
				valDiags := gohcl.DecodeExpression(attr.Expr, nil, &description)
				diags = append(diags, valDiags...)
				o.Description = description
			}

			if attr, defined := content.Attributes["type"]; defined {
				var typeExpr string
				var typeExprAsStr string
				// Older versions of HCL expected the type
				// to be a string containing a keyword, so we'll need to
				// handle that as a special case first for backward compatibility.
				valDiags := gohcl.DecodeExpression(attr.Expr, nil, &typeExprAsStr)
				if !valDiags.HasErrors() {
					typeExpr = typeExprAsStr
				} else {
					// Since HCL may evolve its type expression syntax in
					// future versions, we don't want to be overly-strict in how
					// we handle it here, and so we'll instead just take the raw
					// source provided by the user, using the source location
					// information in the expression object
					rng := attr.Expr.Range()
					typeExpr = string(rng.SliceBytes(file.Bytes))
				}
				o.Type = typeExpr
			}

		case "component":

			content, _, contentDiags := block.Body.PartialContent(componentSchema)
			diags = append(diags, contentDiags...)

			name := block.Labels[0]
			c := &Component{
				Name: name,
				Pos:  sourcePosHCL(block.DefRange),
			}

			stack.Components[name] = c

			if attr, defined := content.Attributes["source"]; defined {
				var source string
				valDiags := gohcl.DecodeExpression(attr.Expr, nil, &source)
				diags = append(diags, valDiags...)
				c.Source = source
			}

		case "required_providers":
			reqs, reqsDiags := decodeRequiredProvidersBlock(block, file)
			diags = append(diags, reqsDiags...)
			for name, req := range reqs {
				if _, exists := stack.RequiredProviders[name]; !exists {
					// For stacks, we only care about the source, not version constraints
					stack.RequiredProviders[name] = &ProviderRequirement{
						Source: req.Source,
					}
				} else {
					if req.Source != "" {
						source := stack.RequiredProviders[name].Source
						if source != "" && source != req.Source {
							diags = append(diags, &hcl.Diagnostic{
								Severity: hcl.DiagError,
								Summary:  "Multiple provider source attributes",
								Detail:   fmt.Sprintf("Found multiple source attributes for provider %s: %q, %q", name, source, req.Source),
								Subject:  &block.DefRange,
							})
						} else {
							stack.RequiredProviders[name].Source = req.Source
						}
					}
				}
			}

		case "provider":
			if len(block.Labels) < 2 {
				diags = append(diags, &hcl.Diagnostic{
					Severity: hcl.DiagError,
					Summary:  "Invalid provider block",
					Detail:   "Provider blocks in stacks must have both a provider name and configuration name",
					Subject:  &block.DefRange,
				})
				continue
			}

			_, _, contentDiags := block.Body.PartialContent(providerConfigSchema)
			diags = append(diags, contentDiags...)

			providerName := block.Labels[0]
			_ = block.Labels[1] // configName - not used for metadata extraction

			// For stack providers, we primarily care about tracking that they exist
			// The actual provider configuration is handled differently in stacks
			if _, exists := stack.RequiredProviders[providerName]; !exists {
				stack.RequiredProviders[providerName] = &ProviderRequirement{}
			}

		default:
			// Other block types will be ignored for stacks
		}
	}

	return diags
}

// LoadModuleFromFile reads given file, interprets it and stores in given Module
// This is useful for any caller which does tokenization/parsing on its own
// e.g. because it will reuse these parsed files later for more detailed
// interpretation.
func LoadModuleFromFile(file *hcl.File, mod *Module) hcl.Diagnostics {
	var diags hcl.Diagnostics
	content, _, contentDiags := file.Body.PartialContent(rootSchema)
	diags = append(diags, contentDiags...)

	for _, block := range content.Blocks {
		switch block.Type {

		case "terraform":
			content, _, contentDiags := block.Body.PartialContent(terraformBlockSchema)
			diags = append(diags, contentDiags...)

			if attr, defined := content.Attributes["required_version"]; defined {
				var version string
				valDiags := gohcl.DecodeExpression(attr.Expr, nil, &version)
				diags = append(diags, valDiags...)
				if !valDiags.HasErrors() {
					mod.RequiredCore = append(mod.RequiredCore, version)
				}
			}

			for _, innerBlock := range content.Blocks {
				switch innerBlock.Type {
				case "required_providers":
					reqs, reqsDiags := decodeRequiredProvidersBlock(innerBlock, file)
					diags = append(diags, reqsDiags...)
					for name, req := range reqs {
						if _, exists := mod.RequiredProviders[name]; !exists {
							mod.RequiredProviders[name] = req
						} else {
							if req.Source != "" {
								source := mod.RequiredProviders[name].Source
								if source != "" && source != req.Source {
									diags = append(diags, &hcl.Diagnostic{
										Severity: hcl.DiagError,
										Summary:  "Multiple provider source attributes",
										Detail:   fmt.Sprintf("Found multiple source attributes for provider %s: %q, %q", name, source, req.Source),
										Subject:  &innerBlock.DefRange,
									})
								} else {
									mod.RequiredProviders[name].Source = req.Source
								}
							}

							mod.RequiredProviders[name].VersionConstraints = append(mod.RequiredProviders[name].VersionConstraints, req.VersionConstraints...)
						}
					}
				}
			}

		case "variable":
			content, _, contentDiags := block.Body.PartialContent(variableSchema)
			diags = append(diags, contentDiags...)

			name := block.Labels[0]
			v := &Variable{
				Name: name,
				Pos:  sourcePosHCL(block.DefRange),
			}

			mod.Variables[name] = v

			if attr, defined := content.Attributes["type"]; defined {
				// We handle this particular attribute in a somewhat-tricky way:
				// since Terraform may evolve its type expression syntax in
				// future versions, we don't want to be overly-strict in how
				// we handle it here, and so we'll instead just take the raw
				// source provided by the user, using the source location
				// information in the expression object.
				//
				// However, older versions of Terraform expected the type
				// to be a string containing a keyword, so we'll need to
				// handle that as a special case first for backward compatibility.

				var typeExpr string

				var typeExprAsStr string
				valDiags := gohcl.DecodeExpression(attr.Expr, nil, &typeExprAsStr)
				if !valDiags.HasErrors() {
					typeExpr = typeExprAsStr
				} else {
					rng := attr.Expr.Range()
					typeExpr = string(rng.SliceBytes(file.Bytes))
				}

				v.Type = typeExpr
			}

			if attr, defined := content.Attributes["description"]; defined {
				var description string
				valDiags := gohcl.DecodeExpression(attr.Expr, nil, &description)
				diags = append(diags, valDiags...)
				v.Description = description
			}

			if attr, defined := content.Attributes["deprecated"]; defined {
				var deprecated string
				valDiags := gohcl.DecodeExpression(attr.Expr, nil, &deprecated)
				diags = append(diags, valDiags...)
				v.Deprecated = deprecated
			}

			if attr, defined := content.Attributes["default"]; defined {
				// To avoid the caller needing to deal with cty here, we'll
				// use its JSON encoding to convert into an
				// approximately-equivalent plain Go interface{} value
				// to return.
				val, valDiags := attr.Expr.Value(nil)
				diags = append(diags, valDiags...)
				if val.IsWhollyKnown() { // should only be false if there are errors in the input
					valJSON, err := ctyjson.Marshal(val, val.Type())
					if err != nil {
						// Should never happen, since all possible known
						// values have a JSON mapping.
						panic(fmt.Errorf("failed to serialize default value as JSON: %s", err))
					}
					var def interface{}
					err = json.Unmarshal(valJSON, &def)
					if err != nil {
						// Again should never happen, because valJSON is
						// guaranteed valid by ctyjson.Marshal.
						panic(fmt.Errorf("failed to re-parse default value from JSON: %s", err))
					}
					v.Default = def
				}
			} else {
				v.Required = true
			}

			if attr, defined := content.Attributes["sensitive"]; defined {
				var sensitive bool
				valDiags := gohcl.DecodeExpression(attr.Expr, nil, &sensitive)
				diags = append(diags, valDiags...)
				v.Sensitive = sensitive
			}

		case "output":

			content, _, contentDiags := block.Body.PartialContent(outputSchema)
			diags = append(diags, contentDiags...)

			name := block.Labels[0]
			o := &Output{
				Name: name,
				Pos:  sourcePosHCL(block.DefRange),
			}

			mod.Outputs[name] = o

			if attr, defined := content.Attributes["description"]; defined {
				var description string
				valDiags := gohcl.DecodeExpression(attr.Expr, nil, &description)
				diags = append(diags, valDiags...)
				o.Description = description
			}

			if attr, defined := content.Attributes["deprecated"]; defined {
				var deprecated string
				valDiags := gohcl.DecodeExpression(attr.Expr, nil, &deprecated)
				diags = append(diags, valDiags...)
				o.Deprecated = deprecated
			}

			if attr, defined := content.Attributes["sensitive"]; defined {
				var sensitive bool
				valDiags := gohcl.DecodeExpression(attr.Expr, nil, &sensitive)
				diags = append(diags, valDiags...)
				o.Sensitive = sensitive
			}

		case "provider":

			content, _, contentDiags := block.Body.PartialContent(providerConfigSchema)
			diags = append(diags, contentDiags...)

			name := block.Labels[0]
			// Even if there isn't an explicit version required, we still
			// need an entry in our map to signal the unversioned dependency.
			if _, exists := mod.RequiredProviders[name]; !exists {
				mod.RequiredProviders[name] = &ProviderRequirement{}
			}
			if attr, defined := content.Attributes["version"]; defined {
				var version string
				valDiags := gohcl.DecodeExpression(attr.Expr, nil, &version)
				diags = append(diags, valDiags...)
				if !valDiags.HasErrors() {
					mod.RequiredProviders[name].VersionConstraints = append(mod.RequiredProviders[name].VersionConstraints, version)
				}
			}

			providerKey := name
			var alias string
			if attr, defined := content.Attributes["alias"]; defined {
				valDiags := gohcl.DecodeExpression(attr.Expr, nil, &alias)
				diags = append(diags, valDiags...)
				if !valDiags.HasErrors() && alias != "" {
					providerKey = fmt.Sprintf("%s.%s", name, alias)
				}
			}

			mod.ProviderConfigs[providerKey] = &ProviderConfig{
				Name:  name,
				Alias: alias,
			}

		case "resource", "data":

			content, _, contentDiags := block.Body.PartialContent(resourceSchema)
			diags = append(diags, contentDiags...)

			typeName := block.Labels[0]
			name := block.Labels[1]

			r := &Resource{
				Type: typeName,
				Name: name,
				Pos:  sourcePosHCL(block.DefRange),
			}

			var resourcesMap map[string]*Resource

			switch block.Type {
			case "resource":
				r.Mode = ManagedResourceMode
				resourcesMap = mod.ManagedResources
			case "data":
				r.Mode = DataResourceMode
				resourcesMap = mod.DataResources
			}

			key := r.MapKey()

			resourcesMap[key] = r

			if attr, defined := content.Attributes["provider"]; defined {
				// New style here is to provide this as a naked traversal
				// expression, but we also support quoted references for
				// older configurations that predated this convention.
				traversal, travDiags := hcl.AbsTraversalForExpr(attr.Expr)
				if travDiags.HasErrors() {
					traversal = nil // in case we got any partial results

					// Fall back on trying to parse as a string
					var travStr string
					valDiags := gohcl.DecodeExpression(attr.Expr, nil, &travStr)
					if !valDiags.HasErrors() {
						var strDiags hcl.Diagnostics
						traversal, strDiags = hclsyntax.ParseTraversalAbs([]byte(travStr), "", hcl.Pos{})
						if strDiags.HasErrors() {
							traversal = nil
						}
					}
				}

				// If we get out here with a nil traversal then we didn't
				// succeed in processing the input.
				if len(traversal) > 0 {
					providerName := traversal.RootName()
					alias := ""
					if len(traversal) > 1 {
						if getAttr, ok := traversal[1].(hcl.TraverseAttr); ok {
							alias = getAttr.Name
						}
					}
					r.Provider = ProviderRef{
						Name:  providerName,
						Alias: alias,
					}
				} else {
					diags = append(diags, &hcl.Diagnostic{
						Severity: hcl.DiagError,
						Summary:  "Invalid provider reference",
						Detail:   "Provider argument requires a provider name followed by an optional alias, like \"aws.foo\".",
						Subject:  attr.Expr.Range().Ptr(),
					})
				}
			} else {
				// If provider _isn't_ set then we'll infer it from the
				// resource type.
				r.Provider = ProviderRef{
					Name: resourceTypeDefaultProviderName(r.Type),
				}
			}

			if r.Mode == ManagedResourceMode {
				for _, innerBlock := range content.Blocks {
					if innerBlock.Type != "provisioner" {
						continue
					}

					provisioner, provisionerDiags := decodeProvisionerBlock(innerBlock, file)
					diags = append(diags, provisionerDiags...)
					r.Provisioners = append(r.Provisioners, provisioner)
				}
			}

		case "module":

			content, _, contentDiags := block.Body.PartialContent(moduleCallSchema)
			diags = append(diags, contentDiags...)

			name := block.Labels[0]
			mc := &ModuleCall{
				Name: block.Labels[0],
				Pos:  sourcePosHCL(block.DefRange),
			}

			// check if this is overriding an existing module
			var origSource string
			if origMod, exists := mod.ModuleCalls[name]; exists {
				origSource = origMod.Source
			}

			mod.ModuleCalls[name] = mc

			if attr, defined := content.Attributes["source"]; defined {
				var sourceDiags hcl.Diagnostics
				mc.Source, sourceDiags = decodeExprWithVars(attr.Expr, file)
				diags = append(diags, sourceDiags...)
			}

			if mc.Source == "" {
				mc.Source = origSource
			}

			if attr, defined := content.Attributes["version"]; defined {
				var versionDiags hcl.Diagnostics
				mc.Version, versionDiags = decodeExprWithVars(attr.Expr, file)
				diags = append(diags, versionDiags...)
			}

		case "removed":
			removed, removedDiags := decodeRemovedBlock(block, file)
			diags = append(diags, removedDiags...)
			mod.Removed = append(mod.Removed, removed)

		default:
			// Should never happen because our cases above should be
			// exhaustive for our schema.
			panic(fmt.Errorf("unhandled block type %q", block.Type))
		}
	}

	return diags
}

// decodeExprWithVars decodes a module call's or provider requirement's
// source or version expression to a string.
//
// Terraform 1.15 allows these attributes to reference const input variables and
// local values (see the module source documentation). Such expressions cannot
// be evaluated with an empty evaluation context, so when the expression
// references variables or locals we record its raw source text rather than
// reporting an error. Constant expressions are decoded as before so that
// genuinely wrong-typed values still surface as errors.
func decodeExprWithVars(expr hcl.Expression, file *hcl.File) (string, hcl.Diagnostics) {
	if len(expr.Variables()) > 0 {
		rng := expr.Range()
		return string(rng.SliceBytes(file.Bytes)), nil
	}

	var value string
	valDiags := gohcl.DecodeExpression(expr, nil, &value)
	return value, valDiags
}

func decodeProvisionerBlock(block *hcl.Block, file *hcl.File) (*Provisioner, hcl.Diagnostics) {
	content, configBody, diags := block.Body.PartialContent(provisionerSchema)
	provisioner := &Provisioner{
		Type:      block.Labels[0],
		When:      "create",
		OnFailure: "fail",
		Config:    decodeBodyAttributes(configBody, file),
		Pos:       sourcePosHCL(block.DefRange),
	}

	if attr, exists := content.Attributes["when"]; exists {
		provisioner.When = decodeKeyword(attr.Expr)
	}
	if attr, exists := content.Attributes["on_failure"]; exists {
		provisioner.OnFailure = decodeKeyword(attr.Expr)
	}

	for _, innerBlock := range content.Blocks {
		if innerBlock.Type == "connection" {
			provisioner.Connection = &Connection{
				Config: decodeBodyAttributes(innerBlock.Body, file),
				Pos:    sourcePosHCL(innerBlock.DefRange),
			}
		}
	}

	return provisioner, diags
}

func decodeRemovedBlock(block *hcl.Block, file *hcl.File) (*Removed, hcl.Diagnostics) {
	content, _, diags := block.Body.PartialContent(removedSchema)
	removed := &Removed{
		Pos: sourcePosHCL(block.DefRange),
	}

	if attr, exists := content.Attributes["from"]; exists {
		rng := attr.Expr.Range()
		removed.From = string(rng.SliceBytes(file.Bytes))
		if traversal, travDiags := hcl.AbsTraversalForExpr(attr.Expr); !travDiags.HasErrors() {
			removed.From = traversalString(traversal)
		}
	}

	// A connection block directly inside "removed" acts as the default
	// connection for its provisioners, as with resource blocks.
	var defaultConn *Connection
	for _, innerBlock := range content.Blocks {
		if innerBlock.Type == "connection" {
			defaultConn = &Connection{
				Config: decodeBodyAttributes(innerBlock.Body, file),
				Pos:    sourcePosHCL(innerBlock.DefRange),
			}
		}
	}

	for _, innerBlock := range content.Blocks {
		switch innerBlock.Type {
		case "lifecycle":
			lcContent, _, lcDiags := innerBlock.Body.PartialContent(removedLifecycleSchema)
			diags = append(diags, lcDiags...)
			if attr, exists := lcContent.Attributes["destroy"]; exists {
				var destroy bool
				if valDiags := gohcl.DecodeExpression(attr.Expr, nil, &destroy); !valDiags.HasErrors() {
					removed.Destroy = &destroy
				}
			}
		case "provisioner":
			provisioner, provisionerDiags := decodeProvisionerBlock(innerBlock, file)
			diags = append(diags, provisionerDiags...)
			if provisioner.Connection == nil && defaultConn != nil {
				provisioner.Connection = defaultConn
			}
			removed.Provisioners = append(removed.Provisioners, provisioner)
		}
	}

	return removed, diags
}

// traversalString renders an absolute traversal like "module.foo.aws_instance.bar[0]".
func traversalString(traversal hcl.Traversal) string {
	var sb strings.Builder
	for i, step := range traversal {
		switch ts := step.(type) {
		case hcl.TraverseRoot:
			sb.WriteString(ts.Name)
		case hcl.TraverseAttr:
			if i > 0 {
				sb.WriteByte('.')
			}
			sb.WriteString(ts.Name)
		case hcl.TraverseIndex:
			valJSON, err := ctyjson.Marshal(ts.Key, ts.Key.Type())
			if err != nil {
				return ""
			}
			sb.WriteByte('[')
			sb.Write(valJSON)
			sb.WriteByte(']')
		}
	}
	return sb.String()
}

func decodeKeyword(expr hcl.Expression) string {
	if keyword := hcl.ExprAsKeyword(expr); keyword != "" {
		return keyword
	}

	var keyword string
	if diags := gohcl.DecodeExpression(expr, nil, &keyword); !diags.HasErrors() {
		return keyword
	}
	return ""
}

func decodeBodyAttributes(body hcl.Body, file *hcl.File) map[string]interface{} {
	attrs, _ := body.JustAttributes()
	if len(attrs) == 0 {
		return nil
	}

	config := make(map[string]interface{}, len(attrs))
	for name, attr := range attrs {
		value, diags := attr.Expr.Value(nil)
		if diags.HasErrors() || !value.IsWhollyKnown() {
			rng := attr.Expr.Range()
			config[name] = string(rng.SliceBytes(file.Bytes))
			continue
		}

		valueJSON, err := ctyjson.Marshal(value, value.Type())
		if err != nil {
			panic(fmt.Errorf("failed to serialize provisioner configuration as JSON: %s", err))
		}
		var decoded interface{}
		if err := json.Unmarshal(valueJSON, &decoded); err != nil {
			panic(fmt.Errorf("failed to re-parse provisioner configuration as JSON: %s", err))
		}
		config[name] = decoded
	}
	return config
}
