# Experimental: Network V2 (api-version 2.0) reference topology.
# Requires a provider build from branch feat/network-v2 (see README.md).

terraform {
  required_providers {
    arubacloud = {
      source = "arubacloud/arubacloud"
    }
  }
}

variable "arubacloud_client_id" {
  type      = string
  sensitive = true
}

variable "arubacloud_client_secret" {
  type      = string
  sensitive = true
}

variable "project_id" {
  type = string
}

variable "base_url" {
  description = "API base URL of the environment exposing Network V2 (null = production)."
  type        = string
  default     = null
}

variable "token_issuer_url" {
  type    = string
  default = null
}

provider "arubacloud" {
  client_id        = var.arubacloud_client_id
  client_secret    = var.arubacloud_client_secret
  base_url         = var.base_url
  token_issuer_url = var.token_issuer_url
  resource_timeout = "15m"
  log_level        = "DEBUG" # surfaces with TF_LOG=DEBUG
}

resource "arubacloud_vpc" "prod" {
  name                  = "tf-v2-prod"
  project_id            = var.project_id
  cidr                  = "10.20.0.0/16"
  subnet_prefix_min     = 24
  subnet_prefix_max     = 28
  subnet_prefix_default = 24
  tags                  = ["terraform", "network-v2"]
}

resource "arubacloud_router" "rtr" {
  name       = "tf-v2-rtr"
  project_id = var.project_id
  vpc_id     = arubacloud_vpc.prod.id
}

# Routed subnet.
resource "arubacloud_subnet" "frontend" {
  name        = "frontend"
  project_id  = var.project_id
  vpc_id      = arubacloud_vpc.prod.id
  cidr        = "10.20.10.0/24"
  gateway_ip  = "10.20.10.1"
  router_uri  = arubacloud_router.rtr.uri
  dhcp_ranges = [{ start = "10.20.10.20", end = "10.20.10.240" }]
  dns_servers = ["10.20.0.10"]
}

# Isolated subnet (no gateway, not routed).
resource "arubacloud_subnet" "backup" {
  name         = "backup"
  project_id   = var.project_id
  vpc_id       = arubacloud_vpc.prod.id
  cidr         = "10.20.30.0/24"
  gateway_mode = "None"
}

resource "arubacloud_internetgateway" "igw" {
  name       = "tf-v2-igw"
  project_id = var.project_id
  vpc_id     = arubacloud_vpc.prod.id
  router_id  = arubacloud_router.rtr.id
}

resource "arubacloud_securitygroup" "web" {
  name       = "tf-v2-web"
  project_id = var.project_id
}

resource "arubacloud_securityrule" "https" {
  name              = "https-pubblico"
  project_id        = var.project_id
  security_group_id = arubacloud_securitygroup.web.id
  direction         = "Ingress"
  protocol          = "TCP"
  port_from         = 443
  remote_cidr       = "0.0.0.0/0"
}

resource "arubacloud_networkinterface" "eth0" {
  name                = "web-01-eth0"
  project_id          = var.project_id
  subnet_uri          = arubacloud_subnet.frontend.uri
  security_group_uris = [arubacloud_securitygroup.web.uri]
}

resource "arubacloud_elasticip" "eip" {
  name                 = "tf-v2-eip"
  project_id           = var.project_id
  internet_gateway_uri = arubacloud_internetgateway.igw.uri
  interface_uri        = arubacloud_networkinterface.eth0.uri
}

output "elastic_ip" {
  value = arubacloud_elasticip.eip.address
}

output "nic_private_ip" {
  value = arubacloud_networkinterface.eth0.private_ip
}
