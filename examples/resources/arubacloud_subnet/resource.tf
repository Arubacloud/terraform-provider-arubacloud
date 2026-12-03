resource "arubacloud_subnet" "example" {
  name        = "frontend"
  project_id  = "your-project-id"
  vpc_id      = arubacloud_vpc.example.id
  cidr        = "10.20.10.0/24"
  gateway_ip  = "10.20.10.1"
  router_uri  = arubacloud_router.example.uri
  dhcp_ranges = [{ start = "10.20.10.20", end = "10.20.10.240" }]
  dns_servers = ["10.20.0.10"]
}
