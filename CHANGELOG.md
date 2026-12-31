## 2.0.0 (Unreleased — experimental, branch `feat/network-v2`)

BREAKING CHANGES:

* Network resources move to **Network V2** (`Aruba.Network`, api-version 2.0). Resource names are unchanged, schemas are new: `arubacloud_vpc` (`cidr`, subnet prefix bounds, only tags modifiable), `arubacloud_subnet` (`cidr`, gateway, `router_uri`, DHCP), `arubacloud_securitygroup` (project-level, no `vpc_id`), `arubacloud_securityrule` (immutable, `port_from`/`port_to`, `icmp_*`, `remote_cidr`/`remote_security_group_uri`), `arubacloud_elasticip` (`internet_gateway_uri`, `interface_uri`), `arubacloud_vpcpeering` (`vpc1_uri`, `vpc2_uri`). V1 network resources remain available in the 1.x line.
* `arubacloud_kaas` and its data source move to **KaaS 2.0** (`Aruba.Container`, api-version 2.0) on Network V2. The `network` block references existing Network V2 resources: `subnet_uri_ref` (load balancer subnet), `node_cidr_uri_ref` (node subnet, same VPC) and `security_group_uri_ref`; the cluster API does not create or delete them. Removed `vpc_uri_ref` (the VPC is derived from the load balancer subnet, computed `vpc_uri`), `node_cidr {address, name}`, `security_group_name` and `security_group_id`; new computed `node_cidr_address`. Import ID is `<project_id>/<kaas_id>`. The 1.x KaaS stays in the 1.x line, on Network V1.
* `arubacloud_containerregistry` and its data source move to **Container Registry 2.0** (`Aruba.Container`, api-version 2.0) on Network V2. The `network` block references existing Network V2 resources: `subnet_uri_ref` (its VPC is the VPC of the registry), `security_group_uri_ref` (project scoped) and the optional `public_ip_uri_ref`, which can be added or removed in place but not replaced by another one (plan-time error). Removed `vpc_uri_ref`; new computed `vpc_uri`, `network_interface_uri`, `private_ip` and `fqdn`. `admin_user` and the network and storage references force a new resource. Import ID is `<project_id>/<registry_id>`.
* `arubacloud_dbaas` and its data source move to **DBaaS 2.0** (`Aruba.Database`, api-version 2.0) on Network V2. The `network` block references existing Network V2 resources: `subnet_uri_ref` (its VPC is the VPC of the instance; forces a new resource) and `security_group_uri_ref` (changes in place), and the optional list `elastic_ip_uri_refs` (the i-th Elastic IP exposes node i; added, removed or changed in place). Removed `vpc_uri_ref` and the single `elastic_ip_uri_ref`; new computed `vpc_uri` and `private_ip`. `zone` is read back from the API. Import ID is `<project_id>/<dbaas_id>`. The whole Aruba.Database domain moves to api-version 2.0: `arubacloud_database`, `arubacloud_dbaasuser`, `arubacloud_databasegrant`, `arubacloud_databasebackup` and their data sources keep the 1.x schema and bodies and target DBaaS 2.0 instances.
* `arubacloud_cloudserver` and its data source move to **Cloud Server 2.0** (`Aruba.Compute`, api-version 2.0) on Network V2. The only network reference is `network.network_interface_uri_refs`, the list of existing Network V2 network interfaces (`arubacloud_networkinterface`, at least one, of the same project, possibly in different VPCs): subnet and security groups are set on the interface, and a public address comes from an Elastic IP associated with the interface (`arubacloud_elasticip.interface_uri`). The interface list and `settings.flavor_name` change in place; `zone`, the boot volume, the key pair and `user_data` force a new resource. Name and tags change in place. Removed `vpc_uri_ref`, `subnet_uri_refs`, `securitygroup_uri_refs`, `elastic_ip_uri_ref` and `public_ip`; new `billing_period` and computed `network.interfaces` (URI, VPC, subnet, private address and MAC address of each connected interface). Import ID is `<project_id>/<cloudserver_id>`. The whole Aruba.Compute domain moves to api-version 2.0: `arubacloud_keypair` and its data source keep the 1.x schema.
* Removed: `arubacloud_vpcpeeringroute` (peering routes do not exist in Network V2) and the V1 network data sources (`vpc`, `subnet`, `securitygroup`, `securityrule`, `elasticip`, `vpcpeering`, `vpcpeeringroute`).

BUG FIXES:

* `arubacloud_database`: `project_id` and `dbaas_id` now force a new resource (a new parent DBaaS used to be planned as an in-place update against the old one).
* `arubacloud_databasebackup`: `project_id`, `location`, `zone`, `dbaas_id` and `database` now force a new resource (changes used to be ignored with a warning, leaving the backup bound to the old DBaaS).

FEATURES:

* New resources: `arubacloud_router`, `arubacloud_internetgateway`, `arubacloud_networkinterface`.
* `arubacloud_cloudserver`: the Compute API takes one change per update (one network interface added or removed, or the flavor, or the billing period) and rejects more with 400 `MULTIPLE_CHANGES`. A plan with several changes is applied as a sequence of updates, waiting for the server after each one; the state is saved after every completed update, so after a failure the next plan shows only the changes still to apply. Name and tags go with the first update.

INTERNAL:

* Built against `sdk-go` branch `feat/network-v2` (pseudo-version in `go.mod`), to be replaced by a released sdk-go version.

## 1.1.3 (Unreleased)

SECURITY:

* provider: Built with Go 1.26.12 (Go 1.25 is no longer supported) and updated dependencies with known vulnerabilities: `golang.org/x/net` v0.65.0, `google.golang.org/grpc` v1.86.0, `github.com/go-jose/go-jose/v4` v4.1.9 ([#355](https://github.com/Arubacloud/terraform-provider-arubacloud/issues/355)).
* `arubacloud_vpntunnel`: `properties.vpn_client_settings.psk.secret` (the VPN pre-shared key) is now `Sensitive` and no longer shown in plan output ([#356](https://github.com/Arubacloud/terraform-provider-arubacloud/issues/356)).
* `arubacloud_cloudserver` data source: `user_data` is now `Sensitive`, as in the resource ([#356](https://github.com/Arubacloud/terraform-provider-arubacloud/issues/356)).
* provider: with `log_level = "DEBUG"` or `"TRACE"`, SDK debug logs no longer contain secrets: passwords, client secrets, tokens, private keys, VPN pre-shared keys, kubeconfig content, cloud-init user data and credential headers are shown as `[REDACTED]`. Fixed by upgrading to `sdk-go` v1.3.0 ([sdk-go#374](https://github.com/Arubacloud/sdk-go/issues/374)).
* provider: `base_url` and `token_issuer_url` must now use `https`; plain `http` is accepted only for `localhost`, `127.0.0.1` and `::1`. Requests are also more strictly validated: pagination links to another host are refused and resource IDs are escaped in request paths ([sdk-go#376](https://github.com/Arubacloud/sdk-go/issues/376)).

BUG FIXES:

* provider: HTTP 401 and 403 errors now stop create and wait loops immediately; previously create loops retried them until the timeout. While waiting for a resource to become active, HTTP 429 responses are retried with exponential backoff (1s up to 30s) without counting towards the limit of 3 consecutive errors, and a 404 received after the resource has been seen at least once stops the wait immediately ([#328](https://github.com/Arubacloud/terraform-provider-arubacloud/pull/328)).
* provider: Importing a resource with a composite ID (e.g. `proj-abc/dbaas-xyz/db-xyz`) now fails with a clear error when the ID has more segments than expected, an empty segment, or a leading or trailing slash. Previously extra segments were silently kept in the last part of the ID; surrounding whitespace in each segment is now trimmed ([#329](https://github.com/Arubacloud/terraform-provider-arubacloud/pull/329)).

INTERNAL:

* CI: added a `govulncheck` job; pinned `opentofu/setup-opentofu` to a commit SHA ([#355](https://github.com/Arubacloud/terraform-provider-arubacloud/issues/355)).
* Go 1.26 is now required to build the provider.
* Bumped `sdk-go` to v1.3.0.
* `make lint` no longer installs golangci-lint with `curl | sh`: it uses a local golangci-lint v2 if present, otherwise `go run` of the pinned v2.12.2. `make ci-test` now stops when the linter fails ([#329](https://github.com/Arubacloud/terraform-provider-arubacloud/pull/329)).
* Release: the GoReleaser configuration now uses `version: 2` and `archives.formats`, removing the deprecation warnings printed by GoReleaser v2 at release time. Write permissions are granted only to the release job, which now also publishes a signed SLSA build provenance attestation for each release archive, verifiable with `gh attestation verify` ([#327](https://github.com/Arubacloud/terraform-provider-arubacloud/pull/327)).

## 1.1.2 (December 11, 2026)

BUG FIXES:

* `arubacloud_dbaas`: The Elastic IP set with `elastic_ip_uri` is now actually attached to the DBaaS instance. With `api-version=1.0` the API silently ignored it, leaving the Elastic IP in `NotUsed` state and the node without a floating IP. Fixed by upgrading to `sdk-go` v1.2.0, which uses `api-version=1.1` for DBaaS create, read, update and list and sends the Elastic IP in the new `elasticIpUris` field ([sdk-go#366](https://github.com/Arubacloud/sdk-go/pull/366)).
* provider: API validation errors returned as a field-to-messages map (e.g. `{"errors": {"Name": ["is required"]}}`) are now reported with their field-level details. Previously the SDK failed to decode such bodies, so the diagnostic lost the field errors, the detail and the trace id ([sdk-go#361](https://github.com/Arubacloud/sdk-go/pull/361)).

INTERNAL:

* Bumped `sdk-go` to v1.2.0.

DOCS:

* README: fixed the OpenTofu Registry link.

## 1.1.1 (September 7, 2026)

FEATURES:

* `arubacloud_cloudserver`: Added `public_ip` computed attribute exposing the public IP address of the Elastic IP associated with the server via `network.elastic_ip_uri_ref`. The value is resolved with a secondary `ElasticIPs.Get` call during `Read` and `Create`, so callers no longer need to reference the `arubacloud_elasticip` resource separately to obtain the server's public address. When no Elastic IP is attached, or the address has not yet been assigned, the attribute is `null`.

## 1.1.0 (September 1, 2026)

FEATURES:

* `arubacloud_cloudserver` (resource and data source): Added `private_ip` computed attribute exposing the DHCP-assigned private IPv4 address returned by the API under `properties.privateIp`. The value is populated after `Create` and on every `Read`; it is preserved across `Update` and stable on subsequent plans ([#341](https://github.com/Arubacloud/terraform-provider-arubacloud/issues/341)).

BUG FIXES:

* `arubacloud_blockstorage`: Shrinking `size_gb` now correctly proposes a destroy-and-recreate instead of an in-place update that the API rejects with `Validation: Size: invalid`. Growing the volume is still applied in place ([#344](https://github.com/Arubacloud/terraform-provider-arubacloud/pull/344)).
* `arubacloud_securityrule`: Creating a rule with `protocol = "Any"` or `"ICMP"` and no `port` no longer fails with *"Provider produced inconsistent result after apply"*. The `port` attribute now defaults to `"*"` (matching what the API normalises an omitted port to), so plan and state agree at every phase. The default is not sent to the API ([#339](https://github.com/Arubacloud/terraform-provider-arubacloud/issues/339), [#340](https://github.com/Arubacloud/terraform-provider-arubacloud/pull/340)).

INTERNAL:

* Bumped `sdk-go` to v1.1.0.

DOCS:

* `arubacloud_vpntunnel`: Corrected the descriptions of `vpn_client_settings.psk.cloud_site` and `vpn_client_settings.psk.on_prem_site`. These attributes are IKE identities (`leftid`/`rightid`), not key material — the pre-shared key itself goes into `secret`. The previous wording caused IKE phase-1 failures with no diagnostic pointing back at the configuration ([#342](https://github.com/Arubacloud/terraform-provider-arubacloud/pull/342)).

## 1.0.1 (July 28, 2026)

BUG FIXES:

* `arubacloud_dbaasuser`: Fixed `Create` and `Update` always failing with HTTP 400 `"Password does not match the minimum requirements"`. The underlying SDK was base64-encoding the password before sending it to the API, causing the encoded string (which contains only alphanumeric characters) to fail the API's password policy. Fixed by upgrading to `sdk-go` v1.0.9, which sends the password as plain text ([#351](https://github.com/Arubacloud/sdk-go/issues/351), [sdk-go#352](https://github.com/Arubacloud/sdk-go/pull/352)).

INTERNAL:

* Bumped `sdk-go` to v1.0.9.

## 1.0.0 (July 22, 2026)

NOTES:

* This is the first stable release of the ArubaCloud Terraform Provider. The v1.0.0 designation signals that the provider's resource schema, import formats, and provider configuration attributes are now considered stable. Upgrade from any 0.x release is fully backward-compatible — no configuration or state changes are required.

BUG FIXES:

* `arubacloud_containerregistry`: Fixed `Create` and `Read` hanging when `WaitUntilReady` is called. The SDK's internal polling callback stores the API URI (`/providers/Aruba.Container/containerRegistries/...`) but the SDK's ID extractor only recognises the `registries` path segment, causing every poll to fail with "cannot determine registry ID from Ref". The provider now uses its own `WaitForResourceActive` loop backed by an explicit ID-based `Get` call, bypassing the broken callback ([#292](https://github.com/Arubacloud/terraform-provider-arubacloud/issues/292)).
* `arubacloud_subnet`: Fixed `Create` and `Read` potentially running longer than expected when the subnet reaches an unrecognised settled state. The SDK's `async.WaitFor` continued retrying when `check()` returned a terminal result paired with an error, exhausting all retry attempts instead of stopping immediately. The provider now uses its own `WaitForResourceActive` loop which correctly terminates on any terminal state ([#322](https://github.com/Arubacloud/terraform-provider-arubacloud/issues/322)).

INTERNAL:

* provider: All HTTP requests now carry a `User-Agent` header identifying the provider version (`terraform-provider-arubacloud@<version>`), consistent with the pattern used by other ArubaCloud clients.

## 0.5.2 (July 20, 2026)

BUG FIXES:

* provider: Fixed release signing to use the correct GPG key (`42A7DE3F298D6FB8`, "Arubacloud CLI <community@arubacloud.com>"). Prior releases were signed with a key that was not registered with the OpenTofu Registry, causing `tofu init` to fail with "the provider is not signed with a valid signing key". No functional or provider behaviour changes; this is a re-release for signature verification only
  
## 0.5.1 (July 20, 2026)

FEATURES:

* **OpenTofu compatibility**: The provider is now compatible with OpenTofu in addition to Terraform. No configuration changes are required ([#309](https://github.com/Arubacloud/terraform-provider-arubacloud/issues/309), [#310](https://github.com/Arubacloud/terraform-provider-arubacloud/issues/310), [#311](https://github.com/Arubacloud/terraform-provider-arubacloud/issues/311)).

BUG FIXES:

* `arubacloud_blockstorage`: Extended the default destroy timeout and surfaced semantic delete errors that were previously swallowed ([#293](https://github.com/Arubacloud/terraform-provider-arubacloud/issues/293), [#295](https://github.com/Arubacloud/terraform-provider-arubacloud/issues/295)).
* `arubacloud_cloudserver`: Marked all API-backed mutable fields as `RequiresReplace`. The API has no update endpoint; Terraform now correctly proposes destroy-and-recreate instead of attempting unsupported in-place updates ([#270](https://github.com/Arubacloud/terraform-provider-arubacloud/issues/270)).
* `arubacloud_containerregistry`: `Delete` now retries when the API returns a semantic 400 while the registry is still in a transitional state ([#292](https://github.com/Arubacloud/terraform-provider-arubacloud/issues/292)).
* `arubacloud_dbaas`: Fixed `billing_period` showing as unknown after apply and resolved a cleanup hang at the end of destroy ([#294](https://github.com/Arubacloud/terraform-provider-arubacloud/issues/294)).
* `arubacloud_dbaas`: Fixed catalog and DataCenter errors on `Update` by injecting `engine_id` and `zone` into the request body.
* `arubacloud_databasebackup`: Corrected the wire format and import behaviour for backup resources ([#294](https://github.com/Arubacloud/terraform-provider-arubacloud/issues/294)).
* `arubacloud_elasticip`: Fixed unknown computed fields when `WaitUntilReady` returns an error.
* `arubacloud_securityrule`: Fixed a `Location Invalid 400` error on `Update` by clearing the region field before sending the request.
* provider: Added retry logic for transient TCP EOF failures in `CreateWithTransientRetry` and backup polling loops.

INTERNAL:

* Bumped `sdk-go` to v1.0.7.
* Fixed 5 acceptance-test failures ([#317](https://github.com/Arubacloud/terraform-provider-arubacloud/issues/317), [#318](https://github.com/Arubacloud/terraform-provider-arubacloud/issues/318), [#319](https://github.com/Arubacloud/terraform-provider-arubacloud/issues/319), [#320](https://github.com/Arubacloud/terraform-provider-arubacloud/issues/320), [#321](https://github.com/Arubacloud/terraform-provider-arubacloud/issues/321), [#323](https://github.com/Arubacloud/terraform-provider-arubacloud/pull/323)).

## 0.5.0 (July 6, 2026)

NOTES:

* This release contains no user-facing changes. All work is internal test-layer refactoring; existing configurations, state files, and import IDs are unaffected.

INTERNAL:

* Introduced `internal/acctest/` package with four shared exported helpers (`ProtoV6ProviderFactories`, `PreCheck`, `AccClient`, `ImportIDFromAttrs`) that replace the private equivalents scattered across `internal/provider/provider_test.go`. The shared package is the canonical home for all acceptance-test infrastructure going forward ([#296](https://github.com/Arubacloud/terraform-provider-arubacloud/pull/296)).
* Moved all 48 `TestAcc*` files (22 resource tests, 25 data-source tests, and `provider_drift_test.go`) from `internal/provider/` to `internal/acctest/`, and split three mixed files to keep unit tests in `internal/provider/` ([#297](https://github.com/Arubacloud/terraform-provider-arubacloud/pull/297)).
* Moved `provider_errorcases_test.go` to `internal/acctest/errorcases_test.go`. Schema-level validation tests that use `resource.UnitTest` (no `TF_ACC` required) now live beside the acceptance tests they guard, and the now-empty `internal/provider/provider_test.go` bridge file has been removed ([#298](https://github.com/Arubacloud/terraform-provider-arubacloud/pull/298)).
* Consolidated 12 fragmented unit-test files into their canonical per-resource `{type}_resource_test.go` homes. Each resource now has a single test file for all its unit tests ([#299](https://github.com/Arubacloud/terraform-provider-arubacloud/pull/299)).
* Fixed `run-acceptance-tests.sh` to target `./internal/acctest/` after the test migration so `make testacc` correctly discovers `TestAcc*` tests ([#305](https://github.com/Arubacloud/terraform-provider-arubacloud/pull/305)).

## 0.4.0 (July 2, 2026)

BREAKING CHANGES:

* `arubacloud_vpcpeering`: The `location` attribute has been removed. It was not supported by the API and caused import and refresh failures. Remove it from any existing configurations ([#219](https://github.com/Arubacloud/terraform-provider-arubacloud/issues/219), [#220](https://github.com/Arubacloud/terraform-provider-arubacloud/issues/220)).
* `arubacloud_containerregistry`: The `admin_user` block is now `Required`. Configurations that omitted it will fail plan-time validation. Add the block with the desired admin username to any existing configurations ([#194](https://github.com/Arubacloud/terraform-provider-arubacloud/issues/194)).
* `arubacloud_securityrule`: The `ImportState` ID format now requires `location` as the fourth segment: `<project_id>/<vpc_id>/<security_group_id>/<location>/<id>`. Re-import any security rules that were previously imported with the old three-segment format ([#262](https://github.com/Arubacloud/terraform-provider-arubacloud/pull/262)).

FEATURES:

* **All resources**: Added an optional `timeout` attribute per resource that overrides the provider-level `resource_timeout` for that specific resource. Example: `timeout = "60m"` on a slow `arubacloud_kaas` while keeping the provider default for all other resources ([#188](https://github.com/Arubacloud/terraform-provider-arubacloud/pull/188)).

BUG FIXES:

* `arubacloud_backup`: Fixed `retention_days` drift on `Update` — the current plan value was not being forwarded to the API, causing the field to silently revert to the server default on every apply ([#240](https://github.com/Arubacloud/terraform-provider-arubacloud/pull/240)).
* `arubacloud_backup`: Marked `retention_days` as `RequiresReplace`. The API does not support changing this field in-place; Terraform now proposes a destroy-and-recreate instead of attempting an unsupported update ([#269](https://github.com/Arubacloud/terraform-provider-arubacloud/issues/269)).
* `arubacloud_backup`: Added a propagation poll before `Create` when the source volume was provisioned in the same plan. The backup API returns 404 briefly for newly created volumes, causing spurious create failures ([#206](https://github.com/Arubacloud/terraform-provider-arubacloud/issues/206)).
* `arubacloud_blockstorage`: Marked `type` as `RequiresReplace` — the API returns 400 when attempting to change storage type in-place ([#193](https://github.com/Arubacloud/terraform-provider-arubacloud/issues/193)).
* `arubacloud_blockstorage`: `Delete` now removes all associated snapshots before deleting the volume. The API rejects volume deletion when snapshots still exist, leaving destroy stuck without this ordering fix ([#258](https://github.com/Arubacloud/terraform-provider-arubacloud/issues/258)).
* `arubacloud_cloudserver`: Fixed `Update` to always include the subnet list in the request body — the API returns 400 when the field is null ([#247](https://github.com/Arubacloud/terraform-provider-arubacloud/issues/247)).
* `arubacloud_cloudserver`: Fixed `Update` to always include the security group list in the request body, matching the subnet fix above ([#241](https://github.com/Arubacloud/terraform-provider-arubacloud/pull/241)).
* `arubacloud_cloudserver`: Added a `WaitForResourceActive` call after `Update`. CloudServer updates (e.g. flavor resize) trigger a reboot, leaving the server in a transitional state; the provider now waits for the resource to settle before writing state ([#175](https://github.com/Arubacloud/terraform-provider-arubacloud/issues/175)).
* `arubacloud_cloudserver`: `Read` now detects subnet drift — changes to the subnet list made outside of Terraform are reflected on the next `terraform refresh` ([#188](https://github.com/Arubacloud/terraform-provider-arubacloud/pull/188)).
* `arubacloud_containerregistry`: `Delete` no longer hangs indefinitely when the registry is in `Failed` state. The provider now treats `Failed` as a terminal condition and proceeds with deletion ([#228](https://github.com/Arubacloud/terraform-provider-arubacloud/pull/228)).
* `arubacloud_containerregistry`: Fixed the resource reference construction to prefer the ID-based path, avoiding SDK path mismatches that caused `Read` to fail after `ImportState` ([#239](https://github.com/Arubacloud/terraform-provider-arubacloud/pull/239)).
* `arubacloud_database`: Marked `name` as `RequiresReplace` — the API returns 405 on rename attempts; Terraform now proposes destroy-and-recreate when this field changes ([#264](https://github.com/Arubacloud/terraform-provider-arubacloud/pull/264)).
* `arubacloud_databasebackup`: Extended the database readiness poll before `Create` to 300 seconds and added a retry on propagation lag. Newly created databases can take several minutes before the database backup API recognises them ([#197](https://github.com/Arubacloud/terraform-provider-arubacloud/issues/197), [#210](https://github.com/Arubacloud/terraform-provider-arubacloud/issues/210)).
* `arubacloud_dbaas`: `billing_period` is no longer shown as `(known after apply)` after `Create` — it is now populated from the API response immediately after provisioning ([#238](https://github.com/Arubacloud/terraform-provider-arubacloud/pull/238)).
* `arubacloud_dbaas`: Fixed perpetual `billing_period` drift when the attribute is omitted from config. A `useStateIfConfigNull` plan modifier now preserves the API-assigned value rather than proposing a null diff on every plan ([#195](https://github.com/Arubacloud/terraform-provider-arubacloud/issues/195), [#208](https://github.com/Arubacloud/terraform-provider-arubacloud/issues/208)).
* `arubacloud_dbaasuser`: Added a propagation poll before `Create` to handle the window between a DBaaS instance becoming active and its user management API becoming available ([#209](https://github.com/Arubacloud/terraform-provider-arubacloud/issues/209)).
* `arubacloud_dbaasuser`, `arubacloud_databasegrant`: Marked all attributes as `RequiresReplace` — neither resource has an update endpoint. The provider previously attempted updates, received API errors, and left resources in a broken state ([#252](https://github.com/Arubacloud/terraform-provider-arubacloud/issues/252)).
* `arubacloud_elasticip`: Fixed URI path-segment casing — the provider stored `elasticips` but the API normalises to `elasticIPs`, causing `Read` to fail with 404 on resources created in a previous apply ([#275](https://github.com/Arubacloud/terraform-provider-arubacloud/issues/275)).
* `arubacloud_kaas`: `Read` now preserves `management_ip` and `pod_cidr` from prior state when the API response omits them. These fields are not always returned, causing spurious diffs on subsequent plans ([#276](https://github.com/Arubacloud/terraform-provider-arubacloud/issues/276)).
* `arubacloud_keypair`: Added `RequiresReplace` to `name`, `value`, `location`, and `project_id`. The API has no update endpoint for keypairs; changes to these fields now correctly propose a destroy-and-recreate instead of failing silently ([#278](https://github.com/Arubacloud/terraform-provider-arubacloud/issues/278)).
* `arubacloud_schedulejob`: `Delete` no longer hangs indefinitely when the job is in `Failed` state — the provider now surfaces a warning and proceeds ([#237](https://github.com/Arubacloud/terraform-provider-arubacloud/pull/237), [#245](https://github.com/Arubacloud/terraform-provider-arubacloud/pull/245)).
* `arubacloud_schedulejob`: Fixed the delete poll to treat `Deleted` and `Deleting` as successfully removed, preventing false "resource still exists" errors at the end of destroy ([#280](https://github.com/Arubacloud/terraform-provider-arubacloud/issues/280)).
* `arubacloud_securityrule`: Removed the case-normalising plan modifiers from `properties.protocol` and `properties.target.kind` that were introduced in v0.3.0. They caused perpetual plan diffs for certain protocol values; the API-returned casing is now used as-is ([#271](https://github.com/Arubacloud/terraform-provider-arubacloud/issues/271)).
* `arubacloud_vpc`: `Read` now removes the resource from state when the API returns a `Deleting` status, enabling correct out-of-band drift detection for VPCs being deleted externally ([#279](https://github.com/Arubacloud/terraform-provider-arubacloud/issues/279)).
* `arubacloud_vpcpeering`: Normalised `peer_vpc` to the short resource ID format; removed the unsupported `location` attribute that caused import and refresh failures ([#219](https://github.com/Arubacloud/terraform-provider-arubacloud/issues/219), [#220](https://github.com/Arubacloud/terraform-provider-arubacloud/issues/220)).
* `arubacloud_vpntunnel`: Fixed three schema errors that blocked resource creation: added missing `subnet_cidr` attribute to the local subnet block; corrected `dh_group` to accept numeric group identifiers (`2`, `5`, `14`–`21`) instead of OpenVPN-style names; corrected `pfs` to accept `enable`/`disable` instead of boolean-style values ([#159](https://github.com/Arubacloud/terraform-provider-arubacloud/issues/159)).

## 0.3.0 (June 29, 2026)

ENHANCEMENTS:

* **All resources with enum string fields** (`billing_period`, `type`, `protocol`, `kind`, etc.): Added `stringvalidator.OneOf()` validators to all enum attributes. Terraform now rejects invalid values at plan time with a clear diagnostic instead of forwarding them to the API and surfacing an opaque rejection error ([#170](https://github.com/Arubacloud/terraform-provider-arubacloud/issues/170), [#171](https://github.com/Arubacloud/terraform-provider-arubacloud/issues/171)).
* **18 data sources** (`arubacloud_backup`, `arubacloud_blockstorage`, `arubacloud_database`, `arubacloud_databasebackup`, `arubacloud_databasegrant`, `arubacloud_dbaasuser`, `arubacloud_elasticip`, `arubacloud_keypair`, `arubacloud_kms`, `arubacloud_restore`, `arubacloud_schedulejob`, `arubacloud_securitygroup`, `arubacloud_snapshot`, `arubacloud_vpc`, `arubacloud_vpcpeering`, `arubacloud_vpcpeeringroute`, `arubacloud_vpnroute`, `arubacloud_vpntunnel`): Added the missing `uri` attribute. The `uri` value can now be used directly in `*_uri_ref` attributes of other resources without requiring a separate resource lookup ([#170](https://github.com/Arubacloud/terraform-provider-arubacloud/issues/170), [#171](https://github.com/Arubacloud/terraform-provider-arubacloud/issues/171)).

BUG FIXES:

* **All 24 resources**: Implemented composite `ImportState` using the `<project_id>/<resource_id>` format (e.g., `terraform import arubacloud_vpc.example proj-abc/vpc-xyz`). Previously `ImportState` was either absent or only restored the resource `id`, requiring manual state editing to populate `project_id` ([#160](https://github.com/Arubacloud/terraform-provider-arubacloud/issues/160)).
* **Multiple resources** (`arubacloud_vpnroute`, `arubacloud_vpntunnel`, `arubacloud_schedulejob`, `arubacloud_snapshot`, `arubacloud_vpcpeering`, `arubacloud_vpcpeeringroute`, and others): Added `RequiresReplace` plan modifiers to immutable fields (e.g., `location`, `type`, `billing_period`) that previously had none, replacing silent API rejections on update with a clear plan-time replacement proposal ([#161](https://github.com/Arubacloud/terraform-provider-arubacloud/issues/161)).
* **Multiple resources**: Added `UseStateForUnknown` to stable computed fields (`id`, `uri`) to prevent spurious `(known after apply)` plans on resources that have already been created ([#162](https://github.com/Arubacloud/terraform-provider-arubacloud/issues/162)).
* **Multiple resources** (`arubacloud_elasticip`, `arubacloud_blockstorage`, `arubacloud_backup`, `arubacloud_restore`, and others): Fixed perpetual `billing_period` drift. The API historically returned legacy lowercase variants (`"hourly"`, `"monthly"`, `"yearly"`); the provider now normalises these to canonical form (`"Hour"`, `"Month"`, `"Year"`) when reading state ([#163](https://github.com/Arubacloud/terraform-provider-arubacloud/issues/163)).
* `arubacloud_securityrule`: Added `RequiresReplace` to all `properties.*` attributes. The API does not support in-place property updates; the provider previously attempted the call, received a rejection, and surfaced a runtime error. `RequiresReplace` now surfaces this as a destroy-and-recreate plan before `apply` ([#164](https://github.com/Arubacloud/terraform-provider-arubacloud/issues/164)).
* `arubacloud_backup`, `arubacloud_restore`: Fixed a stale-state bug where `Create` returned the initial API response instead of re-reading the resource after it reached `Active`. Computed attributes (`uri`, `size`, `status`) are now populated from the final settled state ([#166](https://github.com/Arubacloud/terraform-provider-arubacloud/issues/166), [#167](https://github.com/Arubacloud/terraform-provider-arubacloud/issues/167)).
* **Resource wait logic**: Fixed a URI last-segment guard that caused a panic when the API returned a URI with no path segments; the provider now returns an empty string safely ([#168](https://github.com/Arubacloud/terraform-provider-arubacloud/issues/168)).
* **Resource wait logic**: Fixed `remainingTimeout` going negative when the deadline was nearly exhausted — the value is now clamped to a minimum of 1 second before being passed to the SDK retry loop ([#169](https://github.com/Arubacloud/terraform-provider-arubacloud/issues/169)).
* **Resource wait logic** (`WaitForResourceDeleted`): Added initial-check tolerance so the first poll after a delete call does not fail immediately when the resource still appears active — consistent with the behaviour of `WaitForResourceActive` ([#172](https://github.com/Arubacloud/terraform-provider-arubacloud/issues/172)).
* `arubacloud_snapshot` data source: Fixed a nil-pointer panic when reading a snapshot whose associated `volume` field is empty ([#168](https://github.com/Arubacloud/terraform-provider-arubacloud/issues/168)).

## 0.2.0 (June 26, 2026)

BREAKING CHANGES:

* Provider authentication renamed: `api_key` → `client_id`, `api_secret` → `client_secret` ([#134](https://github.com/Arubacloud/terraform-provider-arubacloud/issues/134)).
* Environment variables renamed: `ARUBACLOUD_API_KEY` → `ARUBACLOUD_CLIENT_ID`, `ARUBACLOUD_API_SECRET` → `ARUBACLOUD_CLIENT_SECRET`.
* sdk-go upgraded from v0.1.24 to v1.0.4 — internal builder API migration; no resource schema changes.

FEATURES:

* All 25 resources and 25 data sources migrated to the sdk-go v1.0.4 fluent builder API, eliminating all `pkg/types` imports from production code ([#136](https://github.com/Arubacloud/terraform-provider-arubacloud/issues/136), [#137](https://github.com/Arubacloud/terraform-provider-arubacloud/issues/137), [#138](https://github.com/Arubacloud/terraform-provider-arubacloud/issues/138), [#139](https://github.com/Arubacloud/terraform-provider-arubacloud/issues/139), [#140](https://github.com/Arubacloud/terraform-provider-arubacloud/issues/140), [#141](https://github.com/Arubacloud/terraform-provider-arubacloud/issues/141), [#142](https://github.com/Arubacloud/terraform-provider-arubacloud/issues/142), [#143](https://github.com/Arubacloud/terraform-provider-arubacloud/issues/143)).

BUG FIXES:

* **All resources**: Create timeouts no longer taint the resource. Previously, when a resource did not become active within the timeout the provider returned a hard error, causing Terraform to mark the resource as tainted and propose destroy-and-recreate on the next plan. The provider now emits a warning, preserves the resource ID in state, and allows `Read()` to reconcile the actual backend state on the next `terraform apply` — avoiding unnecessary replacement of resources that are still provisioning.
* **All resources**: The provider-level `resource_timeout` default has been raised from 10 minutes to 30 minutes to accommodate long-running resources such as `arubacloud_kaas` and `arubacloud_containerregistry`. The value can still be overridden in the provider block (e.g. `resource_timeout = "45m"`).
* **All resources**: Fixed a secondary timeout bug where the SDK's internal retry counter (fixed at 60 attempts × 10 s = 10 min) would exhaust before the configured timeout, returning an opaque error that was incorrectly treated as a hard failure. Retry count is now derived from the configured timeout, ensuring the context deadline always fires first and produces a recoverable warning.
* `arubacloud_cloudserver`: Fixed a panic during `Create` and `Read` when the `network`, `settings`, or `storage` nested objects are null or unknown in state. The provider now initialises these with properly-typed null values before attempting to read them, preventing a "MISSING TYPE" framework error for list attributes (`subnet_uri_refs`, `securitygroup_uri_refs`).
* `arubacloud_securityrule`: Fixed perpetual drift on `properties.protocol` and `properties.target.kind`. The API normalises casing (e.g. `"tcp"` → `"TCP"`, `"Ip"` → `"IP"`), which caused Terraform to detect a diff on every plan. The provider now preserves the user's original casing when the API value is semantically identical, eliminating the spurious diff.
* `arubacloud_dbaas`: Fixed perpetual drift on `engine_id`. The API normalises engine identifiers (e.g. `"mysql"` → `"mysql-8.0"`), causing a diff on every plan. The provider now always preserves the state value for this immutable field.
* `arubacloud_dbaas`, `arubacloud_database`, `arubacloud_dbaasuser`, `arubacloud_databasegrant`: Added `UseStateForUnknown()` plan modifier to `id` and `uri` attributes, preventing these computed fields from appearing as `(known after apply)` on plans after the resource has already been created.

NOTES:

* The `uri` attribute on all resources may show a value change during the first `terraform refresh` after upgrading. This is expected (URI path segment casing may differ between SDK versions) and does **not** trigger resource replacement — all `uri` attributes are `Computed: true` and not `ForceNew`.
* See [upgrade guide](docs/guides/upgrade-to-v0.2.0.md) for step-by-step migration instructions.

## 0.1.7 (June 22, 2026)

BUG FIXES:

* **All stateful resources**: Resources that reach a terminal `Failed` state no longer block `terraform destroy` ([#116](https://github.com/Arubacloud/terraform-provider-arubacloud/issues/116)). Previously, `Read()` returned a hard error for `Failed`-state resources, which prevented every subsequent Terraform operation — including `destroy` — from running and left CI pipelines stuck with no automated recovery path. `Read()` now emits a warning instead, populates state normally (the API returns valid metadata for failed resources), and allows Terraform to build a full destroy plan so that `Delete()` is invoked in the correct reverse-dependency order.

## 0.1.6 (May 27, 2026)

BUG FIXES:

* `arubacloud_elasticip`: Fix `billing_period` value sent to the API after backend breaking change — the ElasticIP API now uses `Hour`/`Month`/`Year` (same canonical form as all other resources) instead of the legacy `hourly`/`monthly`/`yearly` lowercase values. The create request was incorrectly sending the old lowercase form, causing API rejections.

## 0.0.1 (January 26, 2026)

FEATURES:

**Resources:**
* `arubacloud_project` - Manage ArubaCloud projects
* `arubacloud_cloudserver` - Manage Cloud Servers (VMs)
* `arubacloud_keypair` - Manage SSH keypairs
* `arubacloud_elasticip` - Manage Elastic IPs
* `arubacloud_blockstorage` - Manage Block Storage volumes
* `arubacloud_snapshot` - Manage Block Storage snapshots
* `arubacloud_vpc` - Manage Virtual Private Clouds
* `arubacloud_subnet` - Manage VPC subnets
* `arubacloud_securitygroup` - Manage Security Groups
* `arubacloud_securityrule` - Manage Security Group rules
* `arubacloud_vpcpeering` - Manage VPC peering connections
* `arubacloud_vpcpeeringroute` - Manage VPC peering routes
* `arubacloud_vpntunnel` - Manage VPN tunnels
* `arubacloud_vpnroute` - Manage VPN routes
* `arubacloud_kaas` - Manage Kubernetes as a Service clusters
* `arubacloud_containerregistry` - Manage Container Registry
* `arubacloud_dbaas` - Manage DBaaS instances
* `arubacloud_database` - Manage databases within DBaaS
* `arubacloud_dbaasuser` - Manage DBaaS users
* `arubacloud_databasegrant` - Manage database grants
* `arubacloud_databasebackup` - Manage database backups
* `arubacloud_backup` - Manage volume backups
* `arubacloud_restore` - Manage volume restores
* `arubacloud_schedulejob` - Manage scheduled jobs
* `arubacloud_kms` - Manage Key Management Service

**Data Sources:**
* All resources have corresponding data sources for importing existing infrastructure

NOTES:
* Initial release of the ArubaCloud Terraform Provider
* Supports all major ArubaCloud services: Compute, Storage, Networking, Kubernetes, DBaaS, and Security
* Provider uses the official ArubaCloud Go SDK
* Resources include automatic waiting for active state after creation
* Comprehensive examples and documentation included
* Known limitation: Key and KMIP resources temporarily disabled pending SDK updates
