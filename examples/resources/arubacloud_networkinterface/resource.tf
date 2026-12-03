resource "arubacloud_networkinterface" "example" {
  name                = "web-01-eth0"
  project_id          = "your-project-id"
  subnet_uri          = arubacloud_subnet.example.uri
  private_ip          = "10.20.10.15"
  security_group_uris = [arubacloud_securitygroup.example.uri]
}
