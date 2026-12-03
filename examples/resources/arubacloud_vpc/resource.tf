resource "arubacloud_vpc" "example" {
  name                  = "prod"
  project_id            = "your-project-id"
  cidr                  = "10.20.0.0/16"
  subnet_prefix_min     = 24
  subnet_prefix_max     = 28
  subnet_prefix_default = 24
  tags                  = ["production"]
}
