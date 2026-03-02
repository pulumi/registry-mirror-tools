package testing

// SamplePackageYAML returns a sample package YAML for testing.
func SamplePackageYAML(name, version, publisher string) string {
	return `name: ` + name + `
version: ` + version + `
publisher: ` + publisher + `
title: ` + name + ` Provider
description: A Pulumi package for managing ` + name + ` resources.
category: Cloud
repo_url: https://github.com/pulumi/pulumi-` + name + `
schema_file_url: https://raw.githubusercontent.com/pulumi/pulumi-` + name + `/v` + version + `/provider/cmd/pulumi-resource-` + name + `/schema.json
logo_url: https://raw.githubusercontent.com/pulumi/pulumi-` + name + `/master/docs/logo.svg
native: true
component: false
featured: false
updated_on: 1700000000
`
}

// SampleComponentYAML returns a sample component package YAML.
func SampleComponentYAML(name, version, publisher string) string {
	return `name: ` + name + `
version: ` + version + `
publisher: ` + publisher + `
title: ` + name + ` Component
description: A Pulumi component package.
category: Cloud
repo_url: https://github.com/pulumiverse/pulumi-` + name + `
schema_file_path: provider/cmd/pulumi-resource-` + name + `/schema.json
logo_url:
native: false
component: true
featured: false
updated_on: 1700000000
`
}

// SampleSchema returns a sample Pulumi schema JSON.
func SampleSchema(name, version string) string {
	return `{
  "name": "` + name + `",
  "displayName": "` + name + `",
  "version": "` + version + `",
  "description": "A Pulumi package for managing ` + name + ` resources.",
  "repository": "https://github.com/pulumi/pulumi-` + name + `",
  "logoUrl": "https://raw.githubusercontent.com/pulumi/pulumi-` + name + `/master/docs/logo.svg",
  "keywords": ["kind/native"],
  "publisher": "Pulumi"
}`
}

// SampleComponentSchema returns a sample component schema.
func SampleComponentSchema(name, version string) string {
	return `{
  "name": "` + name + `",
  "displayName": "` + name + `",
  "version": "` + version + `",
  "description": "A Pulumi component package.",
  "keywords": ["kind/component"],
  "publisher": "Pulumiverse"
}`
}

// SampleParameterizedSchema returns a schema with parameterization.
func SampleParameterizedSchema(name, version, baseName, baseVersion string) string {
	return `{
  "name": "` + name + `",
  "version": "` + version + `",
  "description": "A parameterized provider.",
  "parameterization": {
    "baseProvider": {
      "name": "` + baseName + `",
      "version": "` + baseVersion + `"
    }
  }
}`
}

// SampleDocs returns sample documentation markdown.
func SampleDocs(name string) string {
	return `---
title: ` + name + ` Provider
meta_desc: Learn how to use the ` + name + ` provider.
---

# ` + name + ` Provider

The ` + name + ` provider lets you manage ` + name + ` resources.

## Installation

` + "```bash" + `
pulumi plugin install resource ` + name + `
` + "```" + `
`
}

// SampleInstallConfig returns sample installation configuration markdown.
func SampleInstallConfig(name string) string {
	return `---
title: Installation & Configuration
---

# Installation

` + "```bash" + `
pulumi plugin install resource ` + name + `
` + "```" + `

# Configuration

Set the following configuration options:

- ` + "`region`" + ` - The region to deploy resources to.
`
}

// OpenTofuPackageYAML returns a sample OpenTofu bridged package YAML.
func OpenTofuPackageYAML(name, version, publisher string) string {
	return `name: ` + name + `
version: ` + version + `
publisher: ` + publisher + `
title: ` + name + ` Provider
description: A Pulumi package bridged from OpenTofu.
category: Cloud
repo_url: https://github.com/opentofu/terraform-provider-` + name + `
schema_file_url: https://example.com/schema.json
logo_url:
native: false
component: false
featured: false
updated_on: 1700000000
`
}

// StartPublishResponseJSON returns a sample start publish response.
func StartPublishResponseJSON(operationID string) string {
	return `{
  "operationId": "` + operationID + `",
  "uploadURLs": {
    "schema": "https://storage.example.com/upload/schema?token=abc",
    "index": "https://storage.example.com/upload/index?token=def",
    "installationConfiguration": "https://storage.example.com/upload/install?token=ghi"
  }
}`
}
