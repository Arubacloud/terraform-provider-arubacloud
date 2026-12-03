resource "arubacloud_internetgateway" "example" {
  name       = "igw-prod"
  project_id = "your-project-id"
  vpc_id     = arubacloud_vpc.example.id
  router_id  = arubacloud_router.example.id
}
