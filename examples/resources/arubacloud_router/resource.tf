resource "arubacloud_router" "example" {
  name       = "rtr-prod"
  project_id = "your-project-id"
  vpc_id     = arubacloud_vpc.example.id
}
