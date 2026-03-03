# Registry Mirror Tools

Tools for publishing Pulumi provider packages.

![Attended mode publishing](assets/publish-attended-mode.png)

## Examples

### CI: publish on release

```yaml
# .github/workflows/release.yml
publish:
  runs-on: ubuntu-latest
  steps:
    - uses: actions/checkout@v4

    - name: Publish to registry
      env:
        PULUMI_ACCESS_TOKEN: ${{ secrets.PULUMI_ACCESS_TOKEN }}
        GITHUB_TOKEN: ${{ secrets.GITHUB_TOKEN }}
      run: |
        echo "pulumi/pulumi/my-provider@${{ github.ref_name }}" | \
          registry-mirror-publish
```

### Backfill: full registry

```bash
# All versions of all packages
registry-mirror-scope | \
  registry-mirror-publish --api-url https://api.your-instance.com

# Or specific high-value packages
registry-mirror-scope --packages aws,gcp,azure-native,kubernetes,random | \
  registry-mirror-publish --api-url https://api.your-instance.com
```

### Backfill: latest major versions

```bash
# Latest 3 majors of aws, gcp, and azure-native
registry-mirror-scope --packages aws,gcp,azure-native --latest-per-major --major-count 3 | \
  registry-mirror-publish --api-url https://api.your-instance.com
```

### Publish specific versions

```bash
# Single package version
echo "pulumi/pulumi/aws@6.50.0" | \
  registry-mirror-publish --api-url https://api.your-instance.com

# Multiple specific versions
cat <<EOF | registry-mirror-publish --api-url https://api.your-instance.com
pulumi/pulumi/aws@6.50.0
pulumi/pulumi/aws@6.49.0
pulumi/pulumi/random@4.15.0
EOF
```

### Filter versions before publishing

```bash
# Versions >= 6.0.0 only
registry-mirror-scope --packages aws --versions ">=6.0.0" | \
  registry-mirror-publish

# Latest of each major, but only majors >= 5
registry-mirror-scope --packages aws --versions ">=5.0.0" --latest-per-major | \
  registry-mirror-publish

# Dry run to see what would be published
registry-mirror-scope --packages aws --latest-per-major | \
  registry-mirror-publish --dry-run
```

### Inspect artifacts before publishing

```bash
# Extract artifacts to disk
registry-mirror-scope --packages random --versions ">=4.15.0" | \
  registry-mirror-dig --output /tmp/artifacts

# Inspect the output
ls /tmp/artifacts/random/4.15.0/
# -> random.yaml  schema.json  _index.md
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
| `--latest-per-major` | Select only latest version per major |
| `--major-count N` | Limit to N most recent majors |
| `--format` | Output format: `lines` (default) or `json` |

### registry-mirror-publish

Publishes packages to the registry API (performs dig internally).

| Flag | Description |
|------|-------------|
| `--api-url` | Registry API URL |
| `--dry-run` | Show what would be published |
| `--attended` | Interactive confirmation prompt |
| `--no-resolve-deps` | Fail instead of auto-resolving dependencies |
| `--max-retries` | Retries for transient errors (default: 3) |

### registry-mirror-dig

Extracts artifacts via git archaeology (use when you need to inspect before publishing).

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
- `registry://packages/pulumi/pulumi/random@4.15.0` (full URL also accepted)
