# Container Registry 2.0 on Network V2.
# The subnet, the security group and the Elastic IP are existing Network V2
# resources (arubacloud_subnet, arubacloud_securitygroup, arubacloud_elasticip):
# the registry does not create or delete them. Its VPC is the VPC of the subnet.

resource "arubacloud_containerregistry" "example" {
  name       = "example-container-registry"
  location   = "ITBG-Bergamo"  # Change to your region
  project_id = "your-project-id"  # Replace with your project ID
  tags       = ["container", "test"]

  # Network configuration
  network = {
    subnet_uri_ref         = arubacloud_subnet.example.uri
    security_group_uri_ref = arubacloud_securitygroup.example.uri
    # Optional: can be added or removed in place, not replaced by another one.
    public_ip_uri_ref      = arubacloud_elasticip.example.uri
  }

  # Storage configuration
  storage = {
    block_storage_uri_ref = arubacloud_blockstorage.example.uri
  }

  # Optional settings
  billing_period = "Hour"

  settings = {
    admin_user               = "adminuser"
    concurrent_users_flavor  = "Small"  # Options: Small, Medium, HighPerf
  }
}
