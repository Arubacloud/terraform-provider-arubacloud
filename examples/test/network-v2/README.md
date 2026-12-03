# Network V2 — reference topology (experimental)

VPC → Router → routed and isolated Subnets → Internet Gateway → Security Group + rule →
Network Interface → Elastic IP, with the provider 2.x network resources (Network V2, api-version 2.0).

## Use a local provider build

Provider 2.x network resources exist only on branch `feat/network-v2`, which
pins `sdk-go` branch `feat/network-v2` by pseudo-version (no local checkout needed):

```bash
git clone -b feat/network-v2 git@github.com:Arubacloud/terraform-provider-arubacloud.git
cd terraform-provider-arubacloud
go install .           # installs terraform-provider-arubacloud in $(go env GOPATH)/bin
```

`~/.terraformrc`:

```hcl
provider_installation {
  dev_overrides {
    "arubacloud/arubacloud" = "/home/<user>/go/bin"
  }
  direct {}
}
```

With `dev_overrides` skip `terraform init` and run directly:

```bash
export TF_VAR_arubacloud_client_id=...      # never commit credentials
export TF_VAR_arubacloud_client_secret=...
export TF_VAR_project_id=...
export TF_VAR_base_url=https://<environment-with-network-v2>
terraform plan
terraform apply
terraform destroy
```

Without an environment exposing Network V2 the same flow runs against an
in-memory fake: `go test ./internal/acctest/ -run TestUnitNetworkV2`.
