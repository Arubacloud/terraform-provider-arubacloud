resource "arubacloud_cloudserver" "basic" {
  name           = "example-cloudserver"
  location       = "ITBG-Bergamo"
  project_id     = arubacloud_project.example.id
  zone           = "ITBG-1"
  billing_period = "Hour"
  tags           = ["compute", "example"]

  # Network V2: existing network interfaces of the project, possibly in
  # different VPCs (subnet and security groups are set on the interface).
  # VPC and private address of each interface are in network.interfaces.
  # For a public address associate an Elastic IP with the interface
  # (arubacloud_elasticip.interface_uri). The server does not create or
  # delete the interfaces; the list can change in place.
  network = {
    network_interface_uri_refs = [arubacloud_networkinterface.example.uri]
  }

  settings = {
    flavor_name      = "CSO4A8" # 4 CPU, 8GB RAM (see https://api.arubacloud.com/docs/metadata/#cloudserver-flavors)
    key_pair_uri_ref = arubacloud_keypair.example.uri
    # Optional: cloud-init user data for bootstrapping (raw cloud-init YAML content)
    # user_data      = file("cloud-init.yaml")
  }

  storage = {
    boot_volume_uri_ref = arubacloud_blockstorage.example.uri
  }
}
