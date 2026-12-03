resource "arubacloud_vpcpeering" "example" {
  name       = "prod-to-shared"
  project_id = "your-project-id"
  vpc1_uri   = arubacloud_vpc.prod.uri
  vpc2_uri   = arubacloud_vpc.shared.uri
}
