package acctest

// End-to-end unit test of the Aruba.Compute 2.0 domain: arubacloud_cloudserver
// on Network V2 network interfaces (possibly in different VPCs of the same
// project) and arubacloud_keypair (1.x schema,
// api-version 2.0). The real Terraform binary drives the provider against the
// in-memory V2 fake.

import (
	"encoding/json"
	"fmt"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/knownvalue"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/hashicorp/terraform-plugin-testing/tfjsonpath"
)

// compute handles the Aruba.Compute 2.0 Cloud Server paths and the 409 on
// network interfaces used by a server. It returns false for every other request.
func (f *fakeV2API) compute(w http.ResponseWriter, method, p string, body map[string]any) bool {
	fail := func(code int, field, msg string) bool {
		w.WriteHeader(code)
		_ = json.NewEncoder(w).Encode(map[string]any{"title": msg, "status": code,
			"errors": []any{map[string]any{"field": field, "message": msg}}})
		return true
	}
	if method == http.MethodDelete && strings.Contains(p, "/networkInterfaces/") {
		if u := f.cloudServerUsing(p, ""); u != "" {
			return fail(http.StatusConflict, "", "LinkedResourcesFound: the interface is used by "+u)
		}
		return false
	}
	if !strings.Contains(p, "/providers/Aruba.Compute/cloudServers") || (method != http.MethodPost && method != http.MethodPut) {
		return false // GET and DELETE: generic store
	}
	props := asMap(body["properties"])
	for _, k := range []string{"vpc", "vpcPreset", "subnets", "securityGroups", "elasticIp"} {
		if _, ok := props[k]; ok {
			return fail(http.StatusBadRequest, "properties."+k, k+" is not accepted in 2.0")
		}
	}
	nicsIn, _ := props["networkInterfaces"].([]any)
	if len(nicsIn) == 0 {
		return fail(http.StatusBadRequest, "properties.networkInterfaces", "at least one network interface")
	}
	var old map[string]any
	if method == http.MethodPut {
		if old = f.items[p]; old == nil {
			return fail(http.StatusNotFound, "", "Not Found")
		}
		op := asMap(old["properties"])
		for _, k := range []string{"dataCenter", "bootVolume", "keyPair"} {
			if v, sent := props[k]; sent && fmt.Sprint(v) != fmt.Sprint(op[k]) {
				return fail(http.StatusBadRequest, "properties."+k, k+" cannot be changed")
			}
		}
		// One change per update, as the Compute API: one interface added or removed, or the flavor,
		// or the billing period; name and tags do not count.
		if cloudServerChanges(op, props) > 1 {
			w.WriteHeader(http.StatusBadRequest)
			_ = json.NewEncoder(w).Encode(map[string]any{"title": "One or more validation errors occurred.", "status": 400,
				"errors": []any{map[string]any{"errorLabel": "COMPUTE.CLOUD_SERVER.MULTIPLE_CHANGES",
					"errorMessage": "Only one change of the Cloud Server at a time.", "field": "properties"}}})
			return true
		}
		if props["flavorName"] == "CSOFAIL" {
			return fail(http.StatusBadRequest, "properties.flavorName", "No product was found for the flavor.")
		}
	}
	project := p[:strings.Index(p, "/providers/")]
	seen := map[string]bool{}
	var nics, links []any
	for i, x := range nicsIn {
		u, _ := asMap(x)["uri"].(string)
		field := fmt.Sprintf("properties.networkInterfaces[%d].uri", i)
		nic := f.items[u]
		switch {
		case !strings.HasPrefix(u, project+"/"):
			return fail(http.StatusBadRequest, field, "the network interface belongs to another project")
		case nic == nil || !strings.Contains(u, "/networkInterfaces/"):
			return fail(http.StatusBadRequest, field, "network interface not found: "+u)
		case seen[u]:
			return fail(http.StatusBadRequest, field, "repeated network interface")
		case f.cloudServerUsing(u, p) != "":
			return fail(http.StatusBadRequest, field, "the network interface is used by another Cloud Server")
		}
		seen[u] = true
		np := asMap(nic["properties"])
		subnet, _ := asMap(np["subnet"])["uri"].(string)
		ip, _ := np["privateIp"].(string)
		// VPC, subnet and address are derived for each interface.
		nics = append(nics, map[string]any{"uri": u,
			"vpc":    map[string]any{"uri": subnet[:strings.Index(subnet, "/subnets/")]},
			"subnet": map[string]any{"uri": subnet}, "privateIp": ip,
			"macAddress": fmt.Sprintf("fa:16:3e:00:00:%02x", i+1), "ips": []any{ip}})
		links = append(links, map[string]any{"uri": u, "strictCorrelation": true})
	}
	props["flavor"] = map[string]any{"name": props["flavorName"]}
	delete(props, "flavorName")
	delete(props, "userData")
	props["networkInterfaces"], props["linkedResources"] = nics, links
	if old != nil {
		for _, k := range []string{"dataCenter", "bootVolume", "keyPair"} {
			props[k] = asMap(old["properties"])[k]
		}
		old["properties"] = props
		md, bmd := asMap(old["metadata"]), asMap(body["metadata"])
		md["name"], md["tags"] = bmd["name"], bmd["tags"]
		w.WriteHeader(http.StatusAccepted)
		_ = json.NewEncoder(w).Encode(old)
		return true
	}
	f.seq++
	id := fmt.Sprintf("%024x", f.seq)
	md := asMap(body["metadata"])
	md["id"], md["uri"] = id, p+"/"+id
	body["metadata"], body["properties"] = md, props
	body["status"] = map[string]any{"state": "Active"}
	f.items[p+"/"+id] = body
	w.WriteHeader(http.StatusCreated)
	_ = json.NewEncoder(w).Encode(body)
	return true
}

// cloudServerChanges counts the property changes of a Cloud Server update body against the
// stored server: flavor, billing period, each interface added or removed, a new order.
func cloudServerChanges(stored, next map[string]any) int {
	n := 0
	if asMap(stored["flavor"])["name"] != next["flavorName"] {
		n++
	}
	if fmt.Sprint(asMap(stored["billingPlan"])["billingPeriod"]) != fmt.Sprint(asMap(next["billingPlan"])["billingPeriod"]) {
		n++
	}
	uris := func(p map[string]any) []string {
		var out []string
		l, _ := p["networkInterfaces"].([]any)
		for _, x := range l {
			u, _ := asMap(x)["uri"].(string)
			out = append(out, u)
		}
		return out
	}
	a, b := uris(stored), uris(next)
	for _, u := range a {
		if !slices.Contains(b, u) {
			n++
		}
	}
	for _, u := range b {
		if !slices.Contains(a, u) {
			n++
		}
	}
	if n == 0 && !slices.Equal(a, b) {
		n++
	}
	return n
}

// cloudServerUsing returns the Cloud Server (other than self) connected to the
// network interface nic, or "".
func (f *fakeV2API) cloudServerUsing(nic, self string) string {
	for uri, it := range f.items {
		if !strings.Contains(uri, "/cloudServers/") || uri == self {
			continue
		}
		nics, _ := asMap(it["properties"])["networkInterfaces"].([]any)
		for _, x := range nics {
			if asMap(x)["uri"] == nic {
				return uri
			}
		}
	}
	return ""
}

func cloudServerConfig(baseURL, nics, flavor, boot string) string {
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

resource "arubacloud_internetgateway" "igw" {
  name       = "igw-prod"
  project_id = local.project
  vpc_id     = arubacloud_vpc.prod.id
  router_id  = arubacloud_router.rtr.id
}

resource "arubacloud_subnet" "web" {
  name       = "web"
  project_id = local.project
  vpc_id     = arubacloud_vpc.prod.id
  cidr       = "10.20.10.0/24"
  router_uri = arubacloud_router.rtr.uri
}

resource "arubacloud_subnet" "other" {
  name       = "other"
  project_id = local.project
  vpc_id     = arubacloud_vpc.other.id
  cidr       = "10.30.10.0/24"
}

resource "arubacloud_securitygroup" "web" {
  name       = "sg-web"
  project_id = local.project
}

resource "arubacloud_networkinterface" "eth0" {
  name                = "web-01-eth0"
  project_id          = local.project
  subnet_uri          = arubacloud_subnet.web.uri
  private_ip          = "10.20.10.15"
  security_group_uris = [arubacloud_securitygroup.web.uri]
}

resource "arubacloud_networkinterface" "eth1" {
  name                = "web-01-eth1"
  project_id          = local.project
  subnet_uri          = arubacloud_subnet.web.uri
  private_ip          = "10.20.10.16"
  security_group_uris = [arubacloud_securitygroup.web.uri]
}

resource "arubacloud_networkinterface" "other" {
  name       = "other-eth0"
  project_id = local.project
  subnet_uri = arubacloud_subnet.other.uri
  private_ip = "10.30.10.15"
}

resource "arubacloud_elasticip" "web" {
  name                 = "eip-web-01"
  project_id           = local.project
  internet_gateway_uri = arubacloud_internetgateway.igw.uri
  interface_uri        = arubacloud_networkinterface.eth0.uri
}

resource "arubacloud_keypair" "ops" {
  name       = "ops"
  project_id = local.project
  location   = "ITBG-Bergamo"
  value      = "ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIOps ops@example"
}

resource "arubacloud_cloudserver" "web" {
  name           = "web-01"
  project_id     = local.project
  location       = "ITBG-Bergamo"
  zone           = "ITBG-1"
  billing_period = "Hour"

  network = {
    network_interface_uri_refs = %[2]s
  }
  settings = {
    flavor_name      = %[3]q
    key_pair_uri_ref = arubacloud_keypair.ops.uri
    user_data        = "#cloud-config\npackages: [nginx]\n"
  }
  storage = {
    boot_volume_uri_ref = "/projects/${local.project}/providers/Aruba.Storage/blockStorages/%[4]s"
  }
}
`, baseURL, nics, flavor, boot)
}

func TestUnitCloudServerV2(t *testing.T) {
	f, srv := newFakeV2API(t)
	const cs = "arubacloud_cloudserver.web"
	const eth0, eth1 = "arubacloud_networkinterface.eth0.uri", "arubacloud_networkinterface.eth1.uri"
	const other = "arubacloud_networkinterface.other.uri"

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
				// At least one interface (plan time).
				Config:      cloudServerConfig(srv.URL, "[]", "CSO4A8", "boot"),
				ExpectError: regexp.MustCompile(`(?s)at least 1`),
			},
			{
				// An interface of another project: rejected by the API.
				Config:      cloudServerConfig(srv.URL, `["/projects/other/providers/Aruba.Network/networkInterfaces/x"]`, "CSO4A8", "boot"),
				ExpectError: regexp.MustCompile(`(?s)another project`),
			},
			{
				// Interfaces in two VPCs of the same project: VPC and address per interface.
				Config: cloudServerConfig(srv.URL, "["+eth0+", "+other+"]", "CSO4A8", "boot"),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(cs, "state", "Active"),
					resource.TestCheckResourceAttrPair(cs, "network.network_interface_uri_refs.0", "arubacloud_networkinterface.eth0", "uri"),
					resource.TestCheckResourceAttr(cs, "network.interfaces.#", "2"),
					resource.TestCheckResourceAttrPair(cs, "network.interfaces.0.uri", "arubacloud_networkinterface.eth0", "uri"),
					resource.TestCheckResourceAttrPair(cs, "network.interfaces.0.vpc_uri", "arubacloud_vpc.prod", "uri"),
					resource.TestCheckResourceAttrPair(cs, "network.interfaces.0.subnet_uri", "arubacloud_subnet.web", "uri"),
					resource.TestCheckResourceAttr(cs, "network.interfaces.0.private_ip", "10.20.10.15"),
					resource.TestCheckResourceAttrPair(cs, "network.interfaces.1.vpc_uri", "arubacloud_vpc.other", "uri"),
					resource.TestCheckResourceAttr(cs, "network.interfaces.1.private_ip", "10.30.10.15"),
					resource.TestCheckResourceAttr(cs, "settings.flavor_name", "CSO4A8"),
					resource.TestCheckResourceAttrPair(cs, "settings.key_pair_uri_ref", "arubacloud_keypair.ops", "uri"),
					resource.TestCheckResourceAttr(cs, "zone", "ITBG-1"),
					// The public address is the Elastic IP of the interface.
					resource.TestCheckResourceAttrPair("arubacloud_elasticip.web", "interface_uri", "arubacloud_networkinterface.eth0", "uri"),
				),
			},
			{
				// Two changes and the second fails: the error says how many steps were applied.
				Config:      cloudServerConfig(srv.URL, "["+eth0+", "+other+", "+eth1+"]", "CSOFAIL", "boot"),
				ExpectError: regexp.MustCompile(`(?s)No product was found.*after 1\s+completed\s+update\s+steps`),
			},
			{
				// Back to two interfaces: the third, added before the failure, goes away.
				Config: cloudServerConfig(srv.URL, "["+eth0+", "+other+"]", "CSO4A8", "boot"),
				Check:  resource.TestCheckResourceAttr(cs, "network.interfaces.#", "2"),
			},
			{
				// A third interface and a bigger flavor: in place, one update each (the API takes one
				// change per request).
				Config: cloudServerConfig(srv.URL, "["+eth0+", "+other+", "+eth1+"]", "CSO8A16", "boot"),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(cs, plancheck.ResourceActionUpdate)},
				},
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(cs, "network.network_interface_uri_refs.#", "3"),
					resource.TestCheckResourceAttr(cs, "network.interfaces.2.private_ip", "10.20.10.16"),
					resource.TestCheckResourceAttr(cs, "settings.flavor_name", "CSO8A16"),
				),
			},
			{
				// The first interface removed: in place, it stays with its Elastic IP.
				Config: cloudServerConfig(srv.URL, "["+other+", "+eth1+"]", "CSO8A16", "boot"),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction(cs, plancheck.ResourceActionUpdate),
						plancheck.ExpectResourceAction("arubacloud_networkinterface.eth0", plancheck.ResourceActionNoop),
					},
				},
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(cs, "network.interfaces.#", "2"),
					resource.TestCheckResourceAttrPair(cs, "network.interfaces.0.vpc_uri", "arubacloud_vpc.other", "uri"),
					resource.TestCheckResourceAttr(cs, "network.interfaces.1.private_ip", "10.20.10.16"),
				),
			},
			{
				// Only the name changes: the interfaces stay known in the plan.
				Config: strings.Replace(cloudServerConfig(srv.URL, "["+other+", "+eth1+"]", "CSO8A16", "boot"), `"web-01"`, `"web-01b"`, 1),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction(cs, plancheck.ResourceActionUpdate),
						plancheck.ExpectKnownValue(cs, tfjsonpath.New("network").AtMapKey("interfaces").AtSliceIndex(1).AtMapKey("private_ip"),
							knownvalue.StringExact("10.20.10.16")),
					},
				},
				Check: resource.TestCheckResourceAttr(cs, "name", "web-01b"),
			},
			{
				ResourceName:            cs,
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateIdFunc:       ImportIDFromAttrs(cs, "project_id", "id"),
				ImportStateVerifyIgnore: []string{"timeout", "settings.user_data"},
			},
			{
				// Another boot volume forces a new server; the interfaces stay.
				Config: cloudServerConfig(srv.URL, "["+other+", "+eth1+"]", "CSO8A16", "boot2"),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction(cs, plancheck.ResourceActionDestroyBeforeCreate),
						plancheck.ExpectResourceAction("arubacloud_networkinterface.eth1", plancheck.ResourceActionNoop),
					},
				},
				Check: resource.TestCheckResourceAttr(cs, "storage.boot_volume_uri_ref",
					"/projects/6acfdf07ea481e8fe803d8a3/providers/Aruba.Storage/blockStorages/boot2"),
			},
		},
	})

	puts := 0
	for _, l := range f.log {
		if !strings.HasSuffix(l, "v=2.0") {
			t.Errorf("request without api-version=2.0: %s", l)
		}
		if strings.HasPrefix(l, "PUT ") && strings.Contains(l, "/cloudServers/") {
			puts++
		}
	}
	// add eth1 (then the flavor fails), remove eth1, add eth1, flavor, remove eth0, rename
	if puts != 7 {
		t.Errorf("Cloud Server updates = %d, want 7 (one change each)", puts)
	}
}
