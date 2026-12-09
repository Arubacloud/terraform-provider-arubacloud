package acctest

// End-to-end unit test of the experimental Network V2 resources: the real
// Terraform binary drives the provider against an in-memory fake of the V2
// API (plus a fake OAuth token endpoint). No credentials, no network.

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

type fakeV2API struct {
	mu    sync.Mutex
	seq   int
	items map[string]map[string]any
	log   []string
}

func newFakeV2API(t *testing.T) (*fakeV2API, *httptest.Server) {
	f := &fakeV2API{items: map[string]map[string]any{}}
	srv := httptest.NewServer(http.HandlerFunc(f.handle))
	t.Cleanup(srv.Close)
	return f, srv
}

func (f *fakeV2API) handle(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	w.Header().Set("Content-Type", "application/json")
	if r.URL.Path == "/token" {
		fmt.Fprint(w, `{"access_token":"fake","token_type":"bearer","expires_in":3600}`)
		return
	}
	f.log = append(f.log, r.Method+" "+r.URL.Path+" v="+r.URL.Query().Get("api-version"))
	var body map[string]any
	if b, _ := io.ReadAll(r.Body); len(b) > 0 {
		_ = json.Unmarshal(b, &body)
	}
	p := r.URL.Path
	if f.container(w, r.Method, p, body) || f.database(w, r.Method, p, body) || f.compute(w, r.Method, p, body) {
		return
	}
	notFound := func() {
		w.WriteHeader(http.StatusNotFound)
		fmt.Fprint(w, `{"title":"Not Found","status":404}`)
	}
	switch r.Method {
	case http.MethodPost:
		f.seq++
		id := fmt.Sprintf("%024x", f.seq)
		md := asMap(body["metadata"])
		md["id"], md["uri"] = id, p+"/"+id
		props := asMap(body["properties"])
		state := "Active"
		if strings.HasSuffix(p, "/elasticIps") {
			props["address"] = "203.0.113.10"
			state = "NotUsed"
			if props["association"] != nil {
				state = "InUse"
			}
		}
		body["status"] = map[string]any{"state": state}
		f.items[p+"/"+id] = body
		w.WriteHeader(http.StatusAccepted)
		_ = json.NewEncoder(w).Encode(body)
	case http.MethodGet:
		it, ok := f.items[p]
		if !ok {
			notFound()
			return
		}
		_ = json.NewEncoder(w).Encode(it)
	case http.MethodPut:
		it, ok := f.items[p]
		if !ok {
			notFound()
			return
		}
		props := asMap(body["properties"])
		if strings.Contains(p, "/elasticIps/") {
			props["address"] = "203.0.113.10"
			st := "NotUsed"
			if props["association"] != nil {
				st = "InUse"
			}
			it["status"] = map[string]any{"state": st}
		}
		it["properties"] = props
		itMD, bodyMD := asMap(it["metadata"]), asMap(body["metadata"])
		itMD["name"], itMD["tags"] = bodyMD["name"], bodyMD["tags"]
		_ = json.NewEncoder(w).Encode(it)
	case http.MethodDelete:
		if _, ok := f.items[p]; !ok {
			notFound()
			return
		}
		delete(f.items, p)
		w.WriteHeader(http.StatusAccepted)
	}
}

// asMap returns v as a JSON object, or an empty one (keeps forcetypeassert quiet).
func asMap(v any) map[string]any {
	if m, ok := v.(map[string]any); ok {
		return m
	}
	return map[string]any{}
}

func networkV2Config(baseURL, tags, eipNIC string) string {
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
  name                  = "prod"
  project_id            = local.project
  cidr                  = "10.20.0.0/16"
  subnet_prefix_min     = 24
  subnet_prefix_max     = 28
  subnet_prefix_default = 24
  tags                  = %[2]s
}

resource "arubacloud_router" "rtr" {
  name       = "rtr-prod"
  project_id = local.project
  vpc_id     = arubacloud_vpc.prod.id
}

resource "arubacloud_subnet" "frontend" {
  name        = "frontend"
  project_id  = local.project
  vpc_id      = arubacloud_vpc.prod.id
  cidr        = "10.20.10.0/24"
  gateway_ip  = "10.20.10.1"
  router_uri  = arubacloud_router.rtr.uri
  dhcp_ranges = [{ start = "10.20.10.20", end = "10.20.10.240" }]
  dns_servers = ["10.20.0.10"]
}

resource "arubacloud_internetgateway" "igw" {
  name       = "igw-prod"
  project_id = local.project
  vpc_id     = arubacloud_vpc.prod.id
  router_id  = arubacloud_router.rtr.id
}

resource "arubacloud_securitygroup" "web" {
  name       = "web"
  project_id = local.project
}

resource "arubacloud_securityrule" "https" {
  name              = "https-pubblico"
  project_id        = local.project
  security_group_id = arubacloud_securitygroup.web.id
  direction         = "Ingress"
  protocol          = "TCP"
  port_from         = 443
  remote_cidr       = "0.0.0.0/0"
}

resource "arubacloud_networkinterface" "eth0" {
  name                = "web-01-eth0"
  project_id          = local.project
  subnet_uri          = arubacloud_subnet.frontend.uri
  private_ip          = "10.20.10.15"
  security_group_uris = [arubacloud_securitygroup.web.uri]
}

resource "arubacloud_elasticip" "eip" {
  name                 = "eip-web-01"
  project_id           = local.project
  internet_gateway_uri = arubacloud_internetgateway.igw.uri
  %[3]s
}
`, baseURL, tags, eipNIC)
}

func TestUnitNetworkV2_Topology(t *testing.T) {
	f, srv := newFakeV2API(t)
	assoc := `interface_uri = arubacloud_networkinterface.eth0.uri`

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
				Config: networkV2Config(srv.URL, `["production"]`, assoc),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("arubacloud_vpc.prod", "state", "Active"),
					resource.TestCheckResourceAttr("arubacloud_vpc.prod", "billing_period", "Hour"),
					resource.TestCheckResourceAttrPair("arubacloud_subnet.frontend", "router_uri", "arubacloud_router.rtr", "uri"),
					resource.TestCheckResourceAttr("arubacloud_subnet.frontend", "gateway_mode", "Explicit"),
					resource.TestCheckResourceAttr("arubacloud_router.rtr", "edition", "Basic"),
					resource.TestCheckResourceAttr("arubacloud_internetgateway.igw", "external_network_kind", "Platform"),
					resource.TestCheckResourceAttr("arubacloud_securityrule.https", "port_to", "443"),
					resource.TestCheckResourceAttr("arubacloud_networkinterface.eth0", "port_security", "true"),
					resource.TestCheckResourceAttr("arubacloud_elasticip.eip", "state", "InUse"),
					resource.TestCheckResourceAttr("arubacloud_elasticip.eip", "address", "203.0.113.10"),
				),
			},
			{
				// Tags-only VPC update and EIP disassociation, in place.
				Config: networkV2Config(srv.URL, `["production", "v2"]`, ""),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction("arubacloud_vpc.prod", plancheck.ResourceActionUpdate),
						plancheck.ExpectResourceAction("arubacloud_elasticip.eip", plancheck.ResourceActionUpdate),
						plancheck.ExpectResourceAction("arubacloud_subnet.frontend", plancheck.ResourceActionNoop),
					},
				},
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("arubacloud_vpc.prod", "tags.#", "2"),
					resource.TestCheckResourceAttr("arubacloud_elasticip.eip", "state", "NotUsed"),
					resource.TestCheckNoResourceAttr("arubacloud_elasticip.eip", "interface_uri"),
				),
			},
			{
				ResourceName:      "arubacloud_subnet.frontend",
				ImportState:       true,
				ImportStateVerify: true,
				ImportStateIdFunc: func(s *terraform.State) (string, error) {
					a := s.RootModule().Resources["arubacloud_subnet.frontend"].Primary.Attributes
					return a["project_id"] + "/" + a["vpc_id"] + "/" + a["id"], nil
				},
				ImportStateVerifyIgnore: []string{"timeout"},
			},
		},
	})

	for _, l := range f.log {
		if !strings.HasSuffix(l, "v=2.0") {
			t.Errorf("request without api-version=2.0: %s", l)
		}
	}
}
