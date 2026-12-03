resource "arubacloud_securityrule" "example" {
  name              = "https-public"
  project_id        = "your-project-id"
  security_group_id = arubacloud_securitygroup.example.id
  direction         = "Ingress"
  protocol          = "TCP"
  port_from         = 443
  remote_cidr       = "0.0.0.0/0"
}
