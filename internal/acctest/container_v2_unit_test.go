package acctest

// End-to-end unit test of arubacloud_kaas (KaaS 2.0 on Network V2): the real
// Terraform binary drives the provider against the in-memory V2 fake, which
// also plays Aruba.Container 2.0 with its network rules.

import (
	"encoding/json"
	"fmt"
	"net/http"
	"regexp"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

// container handles the Aruba.Container 2.0 KaaS paths and the 409 on network
// resources in use. It returns false for every other request.
func (f *fakeV2API) container(w http.ResponseWriter, method, p string, body map[string]any) bool {
	fail := func(code int, field, msg string) bool {
		w.WriteHeader(code)
		_ = json.NewEncoder(w).Encode(map[string]any{"title": msg, "status": code,
			"errors": []any{map[string]any{"field": field, "message": msg}}})
		return true
	}
	if method == http.MethodDelete && strings.Contains(p, "/providers/Aruba.Network/") {
		for _, it := range f.items {
			nw := asMap(asMap(it["properties"])["network"])
			for _, k := range []string{"subnet", "nodeCidr", "securityGroup"} {
				if asMap(nw[k])["uri"] == p {
					return fail(http.StatusConflict, "", "LinkedResourcesFound: the resource is used by a KaaS cluster")
				}
			}
		}
		return false
	}
	if !strings.Contains(p, "/providers/Aruba.Container/kaas") {
		return false
	}
	if strings.HasSuffix(p, "/download") {
		if _, ok := f.items[strings.TrimSuffix(p, "/download")]; !ok {
			return fail(http.StatusNotFound, "", "Not Found")
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"name": "kubeconfig", "content": "YXBpVmVyc2lvbjogdjEKa2luZDogQ29uZmlnCg=="})
		return true
	}
	if method != http.MethodPost && method != http.MethodPut {
		return false // GET and DELETE: generic store
	}
	props := asMap(body["properties"])
	if pools, ok := props["nodePools"].([]any); ok {
		for _, x := range pools {
			np := asMap(x)
			np["instance"] = map[string]any{"name": np["instance"]}
			np["dataCenter"] = map[string]any{"code": np["dataCenter"]}
		}
	}
	if method == http.MethodPut {
		it, ok := f.items[p]
		if !ok {
			return fail(http.StatusNotFound, "", "Not Found")
		}
		for _, k := range []string{"network", "podCidr", "preset"} {
			if _, sent := props[k]; sent {
				return fail(http.StatusBadRequest, "properties."+k, k+" cannot be updated")
			}
		}
		old := asMap(it["properties"])
		for _, k := range []string{"network", "vpc", "podcidr", "preset", "managementIp"} {
			props[k] = old[k]
		}
		it["properties"] = props
		itMD, bodyMD := asMap(it["metadata"]), asMap(body["metadata"])
		itMD["name"], itMD["tags"] = bodyMD["name"], bodyMD["tags"]
		_ = json.NewEncoder(w).Encode(it)
		return true
	}
	// POST: KaaS 2.0 rules (no vpc, three existing V2 references, node subnet in the VPC of the LB subnet).
	if _, ok := props["vpc"]; ok {
		return fail(http.StatusBadRequest, "properties.vpc", "vpc is not accepted in 2.0")
	}
	nw := asMap(props["network"])
	ref := func(k string) (string, map[string]any) {
		u, _ := asMap(nw[k])["uri"].(string)
		return u, f.items[u]
	}
	lbURI, lb := ref("subnet")
	nodeURI, node := ref("nodeCidr")
	sgURI, sg := ref("securityGroup")
	switch {
	case lb == nil:
		return fail(http.StatusBadRequest, "properties.network.subnet.uri", "subnet not found: "+lbURI)
	case node == nil:
		return fail(http.StatusBadRequest, "properties.network.nodeCidr.uri", "subnet not found: "+nodeURI)
	case sg == nil:
		return fail(http.StatusBadRequest, "properties.network.securityGroup.uri", "security group not found: "+sgURI)
	}
	vpc := lbURI[:strings.Index(lbURI, "/subnets/")]
	if !strings.HasPrefix(nodeURI, vpc+"/subnets/") {
		return fail(http.StatusBadRequest, "properties.network.nodeCidr.uri", "the node subnet must be in the VPC of network.subnet")
	}
	asMap(nw["nodeCidr"])["address"] = asMap(node["properties"])["cidr"]
	props["vpc"] = map[string]any{"uri": vpc}
	pod, _ := props["podCidr"].(string)
	if pod == "" {
		pod = "172.16.0.0/16"
	}
	props["podcidr"] = map[string]any{"address": pod}
	delete(props, "podCidr")
	props["managementIp"] = "10.20.64.5"
	if props["ha"] == nil {
		props["ha"] = false
	}
	f.seq++
	id := fmt.Sprintf("%024x", f.seq)
	md := asMap(body["metadata"])
	md["id"], md["uri"] = id, p+"/"+id
	body["status"] = map[string]any{"state": "Active"}
	f.items[p+"/"+id] = body
	w.WriteHeader(http.StatusCreated)
	_ = json.NewEncoder(w).Encode(body)
	return true
}

func kaasConfig(baseURL, nodes, tags, nodeSubnet string) string {
	return fmt.Sprintf(`
provider "arubacloud" {
  client_id        = "fake"
  client_secret    = "fake"
  base_url         = %[1]q
  token_issuer_url = "%[1]s/token"
  resource_timeout = "1m"
}

locals { project = "6acfdf07ea481e8fe803d8a3" }

resource "arubacloud_vpc" "prod" {
  name       = "prod"
  project_id = local.project
  cidr       = "10.20.0.0/16"
}

resource "arubacloud_vpc" "other" {
  name       = "other"
  project_id = local.project
  cidr       = "10.30.0.0/16"
}

resource "arubacloud_router" "rtr" {
  name       = "rtr-prod"
  project_id = local.project
  vpc_id     = arubacloud_vpc.prod.id
}

resource "arubacloud_subnet" "lb" {
  name       = "lb"
  project_id = local.project
  vpc_id     = arubacloud_vpc.prod.id
  cidr       = "10.20.30.0/24"
  router_uri = arubacloud_router.rtr.uri
}

resource "arubacloud_subnet" "nodes" {
  name       = "nodes"
  project_id = local.project
  vpc_id     = arubacloud_vpc.prod.id
  cidr       = "10.20.64.0/22"
  router_uri = arubacloud_router.rtr.uri
}

resource "arubacloud_subnet" "nodes2" {
  name       = "nodes2"
  project_id = local.project
  vpc_id     = arubacloud_vpc.prod.id
  cidr       = "10.20.68.0/22"
}

resource "arubacloud_subnet" "elsewhere" {
  name       = "elsewhere"
  project_id = local.project
  vpc_id     = arubacloud_vpc.other.id
  cidr       = "10.30.64.0/22"
}

resource "arubacloud_securitygroup" "k8s" {
  name       = "sg-k8s-prod"
  project_id = local.project
}

resource "arubacloud_kaas" "k8s" {
  name           = "k8s-prod"
  project_id     = local.project
  location       = "ITBG-Bergamo"
  billing_period = "Hour"
  tags           = %[3]s

  network = {
    subnet_uri_ref         = arubacloud_subnet.lb.uri
    node_cidr_uri_ref      = %[4]s
    security_group_uri_ref = arubacloud_securitygroup.k8s.uri
  }

  settings = {
    kubernetes_version = "1.33.2"
    node_pools = [{
      name     = "pool-1"
      nodes    = %[2]s
      instance = "K2A4"
      zone     = "ITBG-1"
    }]
  }
}
`, baseURL, nodes, tags, nodeSubnet)
}

func TestUnitKaaSV2(t *testing.T) {
	f, srv := newFakeV2API(t)
	const kaas = "arubacloud_kaas.k8s"

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: ProtoV6ProviderFactories,
		CheckDestroy: func(*terraform.State) error {
			f.mu.Lock()
			defer f.mu.Unlock()
			if len(f.items) != 0 {
				return fmt.Errorf("%d resources left after destroy", len(f.items))
			}
			return nil
		},
		Steps: []resource.TestStep{
			{
				// The node subnet of another VPC is rejected by the API.
				Config:      kaasConfig(srv.URL, "3", `["production"]`, "arubacloud_subnet.elsewhere.uri"),
				ExpectError: regexp.MustCompile(`(?s)node subnet must be in the VPC`),
			},
			{
				Config: kaasConfig(srv.URL, "3", `["production"]`, "arubacloud_subnet.nodes.uri"),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(kaas, "state", "Active"),
					resource.TestCheckResourceAttrPair(kaas, "network.vpc_uri", "arubacloud_vpc.prod", "uri"),
					resource.TestCheckResourceAttrPair(kaas, "network.subnet_uri_ref", "arubacloud_subnet.lb", "uri"),
					resource.TestCheckResourceAttrPair(kaas, "network.node_cidr_uri_ref", "arubacloud_subnet.nodes", "uri"),
					resource.TestCheckResourceAttrPair(kaas, "network.security_group_uri_ref", "arubacloud_securitygroup.k8s", "uri"),
					resource.TestCheckResourceAttr(kaas, "network.node_cidr_address", "10.20.64.0/22"),
					resource.TestCheckResourceAttr(kaas, "network.pod_cidr", "172.16.0.0/16"),
					resource.TestCheckResourceAttr(kaas, "settings.node_pools.0.instance", "K2A4"),
					resource.TestCheckResourceAttr(kaas, "management_ip", "10.20.64.5"),
					resource.TestCheckResourceAttr(kaas, "kubeconfig", "apiVersion: v1\nkind: Config\n"),
				),
			},
			{
				// Tags and node count change in place; the network is untouched.
				Config: kaasConfig(srv.URL, "4", `["production", "v2"]`, "arubacloud_subnet.nodes.uri"),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction(kaas, plancheck.ResourceActionUpdate),
						plancheck.ExpectResourceAction("arubacloud_subnet.nodes", plancheck.ResourceActionNoop),
					},
				},
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(kaas, "settings.node_pools.0.nodes", "4"),
					resource.TestCheckResourceAttr(kaas, "tags.#", "2"),
				),
			},
			{
				ResourceName:            kaas,
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateIdFunc:       importID(kaas, "project_id", "id"),
				ImportStateVerifyIgnore: []string{"timeout"},
			},
			{
				// Another node subnet forces a new cluster; the old subnet stays.
				Config: kaasConfig(srv.URL, "4", `["production", "v2"]`, "arubacloud_subnet.nodes2.uri"),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction(kaas, plancheck.ResourceActionDestroyBeforeCreate),
						plancheck.ExpectResourceAction("arubacloud_subnet.nodes", plancheck.ResourceActionNoop),
					},
				},
				Check: resource.TestCheckResourceAttr(kaas, "network.node_cidr_address", "10.20.68.0/22"),
			},
		},
	})

	for _, l := range f.log {
		if !strings.HasSuffix(l, "v=2.0") {
			t.Errorf("request without api-version=2.0: %s", l)
		}
	}
}

func importID(name string, attrs ...string) resource.ImportStateIdFunc {
	return func(s *terraform.State) (string, error) {
		a := s.RootModule().Resources[name].Primary.Attributes
		parts := make([]string, len(attrs))
		for i, k := range attrs {
			parts[i] = a[k]
		}
		return strings.Join(parts, "/"), nil
	}
}
