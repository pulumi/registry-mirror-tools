# Registry Mirror Tools

Tools for publishing Pulumi provider packages to a registry mirror.

## Tools

Three commands that work together via pipes:

- `registry-mirror-scope` - discovers package versions from the [pulumi/registry](https://github.com/pulumi/registry) git history
- `registry-mirror-publish` - publishes packages to a registry API
- `registry-mirror-dig` - extracts artifacts (schema, docs, metadata) to disk for historical versions

Typical flow: `scope` outputs package specs, `publish` or `dig` reads them from stdin.

![Attended mode publishing](assets/publish-attended-mode.png)

## Examples

All examples assume these environment variables are set:

```bash
export REGISTRY_REPO=/path/to/registry
export GITHUB_TOKEN=ghp_xxx
export PULUMI_ACCESS_TOKEN=pul-xxx
export PULUMI_API_URL=https://api.your-instance.com
```

### Publish a specific version

The simplest case: publish a single package version. The format is `source/publisher/name@version`:

```bash
echo "pulumi/pulumi/aws@6.50.0" | registry-mirror-publish
```

### Discover versions with scope

Use `scope` to find versions from the registry repo's git history. Here we get the latest version of the `random` package (`--minor-count 1` means one version per major):

```bash
registry-mirror-scope --packages random --minor-count 1
```

Pipe to `publish`:

```bash
registry-mirror-scope --packages random --minor-count 1 | registry-mirror-publish
```

### Filter versions

Get the latest 3 major versions of multiple packages:

```bash
registry-mirror-scope \
  --packages aws,gcp,azure-native,kubernetes,random \
  --minor-count 1 \
  --major-count 3 | \
  registry-mirror-publish
```

Or filter by semver range:

```bash
registry-mirror-scope --packages aws --versions ">=6.0.0" | registry-mirror-publish
```

### Preview with dry-run

See what would be published without actually publishing:

```bash
registry-mirror-scope --packages aws --minor-count 1 --major-count 2 | \
  registry-mirror-publish --dry-run
```

### Interactive mode

Review and approve each version before publishing:

```bash
registry-mirror-scope --packages aws,random --major-count 1 | \
  registry-mirror-publish --attended
```

### Extract historical versions

Use `dig` to extract artifacts for historical versions. This produces schema, docs, and metadata files that can be used to build versioned documentation:

```bash
registry-mirror-scope --packages aws --minor-count 1 --major-count 3 | \
  registry-mirror-dig --output ./versioned-docs
```

Output structure:
```
versioned-docs/
  aws/
    7.0.0/
      schema.json
      _index.md
      aws.yaml
    6.50.0/
      ...
```

Use `--skip-existing` for incremental updates when new versions are released.

### CI: publish on registry update

Publish new versions when the pulumi/registry repo is updated. This workflow detects which packages changed and publishes their latest versions:

```yaml
name: Publish to mirror
on:
  push:
    branches: [main]
    paths: ['themes/default/data/registry/packages/*.yaml']

jobs:
  publish:
    runs-on: ubuntu-latest
    steps:
      - uses: actions/checkout@v4
        with:
          repository: pulumi/registry
          fetch-depth: 0

      - name: Publish changed packages
        env:
          REGISTRY_REPO: ${{ github.workspace }}
          GITHUB_TOKEN: ${{ secrets.GITHUB_TOKEN }}
          PULUMI_ACCESS_TOKEN: ${{ secrets.PULUMI_ACCESS_TOKEN }}
          PULUMI_API_URL: https://api.your-instance.com
        run: |
          for file in $(git diff --name-only HEAD~1 'themes/default/data/registry/packages/*.yaml'); do
            registry-mirror-scope --packages "$(basename "$file" .yaml)" --minor-count 1
          done | registry-mirror-publish
```

## Development

### With Nix

Enter the development shell with all required tools:

```bash
nix develop
```

Or with [direnv](https://direnv.net/), add `use flake` to `.envrc`.

Tools provided:

- [Go](https://go.dev/) (1.25+)
- [gopls](https://github.com/golang/tools/tree/master/gopls), [gotools](https://pkg.go.dev/golang.org/x/tools) (editor integration)
- [golangci-lint](https://golangci-lint.run/) (linting)
- [git](https://git-scm.com/) (required for git archaeology)
- [prek](https://github.com/j178/prek) (pre-commit hooks)

### Without Nix

Install the following:

- Go 1.25+
- golangci-lint
- git

Then install pre-commit hooks manually:

```bash
go install github.com/j178/prek@latest
prek install
```

## Setup

### Prerequisites

- Git CLI (2.x+)
- Clone of [pulumi/registry](https://github.com/pulumi/registry) with full history
- GitHub token (for fetching schemas)
- Pulumi access token (for publishing)

### Installation

```bash
# From source
make build

# Or go install
go install github.com/pulumi/registry-mirror-tools/cmd/registry-mirror-scope@latest
go install github.com/pulumi/registry-mirror-tools/cmd/registry-mirror-publish@latest
go install github.com/pulumi/registry-mirror-tools/cmd/registry-mirror-dig@latest
```

### Environment variables

```bash
export REGISTRY_REPO=/path/to/registry    # Required: local registry clone
export GITHUB_TOKEN=ghp_...               # Required: for fetching schemas
export PULUMI_ACCESS_TOKEN=pul-...        # Required: for publishing
export PULUMI_API_URL=https://api...      # Optional: defaults to api.pulumi.com
export CONSOLE_ORG=my-org                 # Optional: org slug for console URLs in output
```

## Reference

### registry-mirror-scope

Enumerates package versions from registry git history.

| Flag | Description |
|------|-------------|
| `--packages` | Comma-separated package names (empty = all) |
| `--versions` | Semver range filter (`>=4.0.0`, `^5.0.0`, `6.x`) |
| `--minor-count N` | Keep N latest minors per major (latest patch each) |
| `--major-count N` | Limit to N most recent majors |
| `--format` | Output format: `lines` (default) or `json` |

### registry-mirror-publish

Publishes packages to the registry API (performs dig internally).

| Flag | Description |
|------|-------------|
| `--api-url` | Registry API URL (default: api.pulumi.com) |
| `--dry-run` | Show what would be published |
| `--attended` | Interactive confirmation prompt |
| `--concurrency` | Parallel workers (default: 4) |
| `--no-resolve-deps` | Fail instead of auto-resolving dependencies |
| `--max-retries` | Retries for transient errors (default: 3) |

### registry-mirror-dig

Extracts artifacts (schema, docs, metadata) for historical versions via git archaeology.

| Flag | Description |
|------|-------------|
| `--output` | Output directory for artifacts |
| `--skip-existing` | Skip packages already in output |
| `--attended` | Interactive confirmation prompt |

### Package spec format

```
source/publisher/name@version
```

Examples:
- `pulumi/pulumi/random@4.15.0`
- `pulumi/pulumiverse/acme@0.14.0`
