resource "arubacloud_elasticip" "example" {
  name                 = "eip-web-01"
  project_id           = "your-project-id"
  internet_gateway_uri = arubacloud_internetgateway.example.uri
  interface_uri        = arubacloud_networkinterface.example.uri
}
