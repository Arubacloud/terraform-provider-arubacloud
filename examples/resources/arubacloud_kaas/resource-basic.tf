# KaaS 2.0 on Network V2 (provider 2.x).
# The network resources are created first and referenced by the cluster:
# the API creates only the cluster and does not create or delete them.

resource "arubacloud_subnet" "lb" {
  name       = "lb"
  project_id = "your-project-id"
  vpc_id     = arubacloud_vpc.example.id
  cidr       = "10.20.30.0/24"
  router_uri = arubacloud_router.example.uri
}

resource "arubacloud_subnet" "nodes" {
  name       = "nodes"
  project_id = "your-project-id"
  vpc_id     = arubacloud_vpc.example.id
  cidr       = "10.20.64.0/22"
  router_uri = arubacloud_router.example.uri
}

resource "arubacloud_securitygroup" "k8s" {
  name       = "sg-k8s"
  project_id = "your-project-id"
}

resource "arubacloud_kaas" "basic" {
  name           = "basic-kaas"
  location       = "ITBG-Bergamo"    # Change to your region
  project_id     = "your-project-id" # Replace with your project ID
  tags           = ["k8s", "test"]
  billing_period = "Hour"

  network = {
    # Subnet where the load balancers of LoadBalancer Services are created.
    # The VPC of the cluster is the VPC of this subnet.
    subnet_uri_ref = arubacloud_subnet.lb.uri

    # Subnet of the cluster nodes, in the same VPC (1.x name: nodeCidr).
    node_cidr_uri_ref = arubacloud_subnet.nodes.uri

    # Security group applied to the cluster nodes.
    security_group_uri_ref = arubacloud_securitygroup.k8s.uri

    # Optional pod CIDR (server default when omitted).
    pod_cidr = "172.16.0.0/16"
  }

  settings = {
    kubernetes_version = "1.33.2" # see https://api.arubacloud.com/docs/metadata#kubernetes-version

    # KaaS flavor K2A4: 2 CPU, 4GB RAM, 40GB storage
    # See https://api.arubacloud.com/docs/metadata#kaas-flavors
    node_pools = [
      {
        name        = "pool-1"
        nodes       = 2
        instance    = "K2A4"
        zone        = "ITBG-1"
        autoscaling = true
        min_count   = 1
        max_count   = 5
      }
    ]

    ha = true
  }
}

# Kubeconfig is available once the cluster is ready (sensitive).
output "kaas_kubeconfig" {
  value     = arubacloud_kaas.basic.kubeconfig
  sensitive = true
}
