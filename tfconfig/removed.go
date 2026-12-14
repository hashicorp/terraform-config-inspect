// Copyright IBM Corp. 2018, 2025
// SPDX-License-Identifier: MPL-2.0

package tfconfig

// Removed represents a "removed" block within a module, which declares that
// a resource or module has been removed from the configuration.
type Removed struct {
	// From is the address of the removed resource or module, as written in
	// the configuration (e.g. "aws_instance.example" or "module.foo").
	From string `json:"from"`

	// Destroy is the value of the lifecycle "destroy" argument. It is nil
	// if the argument was not set or could not be statically decoded;
	// Terraform's default in that case is to destroy the object.
	Destroy *bool `json:"destroy,omitempty"`

	// Provisioners are any "provisioner" blocks within the removed block.
	// Terraform only permits destroy-time provisioners here.
	Provisioners []*Provisioner `json:"provisioners,omitempty"`

	Pos SourcePos `json:"pos"`
}
