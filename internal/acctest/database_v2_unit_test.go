package acctest

// End-to-end unit test of the Aruba.Database 2.0 domain: arubacloud_dbaas on
// Network V2 and its child resources (database, user, grant, backup), which
// keep the 1.x schema and use api-version 2.0. The real Terraform binary drives
// the provider against the in-memory V2 fake.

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

// dbaasNodes is the number of nodes of a fake DBaaS (at most one Elastic IP each).
const dbaasNodes = 2

// database handles the Aruba.Database 2.0 DBaaS paths and the 409 on network
// resources used by a DBaaS. It returns false for every other request.
func (f *fakeV2API) database(w http.ResponseWriter, method, p string, body map[string]any) bool {
	fail := func(code int, field, msg string) bool {
		w.WriteHeader(code)
		_ = json.NewEncoder(w).Encode(map[string]any{"title": msg, "status": code,
			"errors": []any{map[string]any{"field": field, "message": msg}}})
		return true
	}
	if method == http.MethodDelete && strings.Contains(p, "/providers/Aruba.Network/") {
		for uri, it := range f.items {
			if strings.Contains(uri, "/dbaas/") && dbaasUses(it, p) {
				return fail(http.StatusConflict, "", "LinkedResourcesFound: the resource is used by a DBaaS")
			}
		}
		return false
	}
	if method == http.MethodPost && strings.HasSuffix(p, "/providers/Aruba.Database/backups") {
		// Backup of a database of a DBaaS 2.0: the name is assigned by the API.
		props := asMap(body["properties"])
		dbaasURI, _ := asMap(props["dbaas"])["uri"].(string)
		dbName, _ := asMap(props["database"])["name"].(string)
		if f.items[dbaasURI+"/databases/"+dbName] == nil {
			return fail(http.StatusBadRequest, "properties.database", "database not found: "+dbaasURI+"/databases/"+dbName)
		}
		md := asMap(body["metadata"])
		if n, _ := md["name"].(string); n == "" {
			md["name"] = dbName + "-backup"
		}
		body["metadata"] = md
		return false // generic store
	}
	if i := strings.Index(p, "/providers/Aruba.Database/dbaas/"); i >= 0 && strings.Count(p[i:], "/") > 4 {
		return f.dbaasChild(w, method, p, body, fail)
	}
	if !strings.Contains(p, "/providers/Aruba.Database/dbaas") || (method != http.MethodPost && method != http.MethodPut) {
		return false // GET and DELETE: generic store
	}
	props := asMap(body["properties"])
	nw := asMap(props["networking"])
	if _, ok := nw["vpcUri"]; ok {
		return fail(http.StatusBadRequest, "properties.networking.vpcUri", "vpcUri is not accepted in 2.0")
	}
	subnet, _ := nw["subnetUri"].(string)
	sg, _ := nw["securityGroupUri"].(string)
	nicsIn, _ := nw["networkInterfaces"].([]any)
	if len(nicsIn) > dbaasNodes {
		return fail(http.StatusBadRequest, "properties.networking.networkInterfaces", "more entries than nodes")
	}
	seen := map[string]bool{}
	for _, x := range nicsIn {
		e, _ := asMap(x)["elasticIpUri"].(string)
		switch {
		case f.items[e] == nil:
			return fail(http.StatusBadRequest, "properties.networking.networkInterfaces.elasticIpUri", "elastic IP not found: "+e)
		case seen[e]:
			return fail(http.StatusBadRequest, "ElasticIp", "the same Elastic IP appears in more networkInterfaces")
		}
		seen[e] = true
		for uri, it := range f.items {
			if uri != p && strings.Contains(uri, "/dbaas/") && dbaasUses(it, e) {
				return fail(http.StatusBadRequest, "ElasticIp", "ElasticIp is already used or in an invalid state.")
			}
		}
	}
	var old map[string]any
	if method == http.MethodPut {
		it, ok := f.items[p]
		if !ok {
			return fail(http.StatusNotFound, "", "Not Found")
		}
		old = it
		onw := asMap(asMap(it["properties"])["networking"])
		if subnet != asMap(onw["subnet"])["uri"] {
			return fail(http.StatusBadRequest, "Subnet", "Subnet cannot be changed")
		}
		// The security group changes in place; the subnet does not.
		if f.items[sg] == nil {
			return fail(http.StatusBadRequest, "properties.networking.securityGroupUri", "security group not found: "+sg)
		}
	} else {
		switch {
		case f.items[subnet] == nil:
			return fail(http.StatusBadRequest, "properties.networking.subnetUri", "subnet not found: "+subnet)
		case f.items[sg] == nil:
			return fail(http.StatusBadRequest, "properties.networking.securityGroupUri", "security group not found: "+sg)
		}
	}
	id := ""
	if old != nil {
		id, _ = asMap(old["metadata"])["id"].(string)
	} else {
		f.seq++
		id = fmt.Sprintf("%024x", f.seq)
	}
	cidr, _ := asMap(asMap(f.items[subnet])["properties"])["cidr"].(string)
	base := cidr[:strings.LastIndex(cidr, ".")+1]
	project := p[:strings.Index(p, "/providers/")]
	var nics []any
	for i := 0; i < dbaasNodes; i++ {
		nic := map[string]any{"uri": fmt.Sprintf("%s/providers/Aruba.Network/networkInterfaces/db-%s-%d", project, id, i),
			"privateIp": fmt.Sprintf("%s%d", base, 31+i)}
		if i < len(nicsIn) {
			nic["elasticIp"] = map[string]any{"uri": asMap(nicsIn[i])["elasticIpUri"]}
		}
		nics = append(nics, nic)
	}
	props["networking"] = map[string]any{"vpc": map[string]any{"uri": subnet[:strings.Index(subnet, "/subnets/")]},
		"subnet": map[string]any{"uri": subnet}, "securityGroup": map[string]any{"uri": sg}, "networkInterfaces": nics}
	props["privateIpAddress"] = base + "31"
	props["engine"] = map[string]any{"id": asMap(props["engine"])["id"], "type": "MySQL"}
	if a := asMap(props["autoscaling"]); len(a) > 0 {
		status := "Disabled"
		if on, _ := a["enabled"].(bool); on {
			status = "Enabled"
		}
		props["autoscaling"] = map[string]any{"status": status, "availableSpace": a["availableSpace"], "stepSize": a["stepSize"]}
	}
	if old != nil {
		old["properties"] = props
		md, bmd := asMap(old["metadata"]), asMap(body["metadata"])
		md["name"], md["tags"] = bmd["name"], bmd["tags"]
		_ = json.NewEncoder(w).Encode(old)
		return true
	}
	md := asMap(body["metadata"])
	md["id"], md["uri"] = id, p+"/"+id
	body["status"] = map[string]any{"state": "Active"}
	f.items[p+"/"+id] = body
	w.WriteHeader(http.StatusCreated)
	_ = json.NewEncoder(w).Encode(body)
	return true
}

// dbaasChild plays databases, users and grants of a DBaaS 2.0: the 1.x bodies,
// keyed by name, and 404 when the DBaaS (or the database) does not exist.
func (f *fakeV2API) dbaasChild(w http.ResponseWriter, method, p string, body map[string]any, fail func(int, string, string) bool) bool {
	rest := p[strings.Index(p, "/providers/Aruba.Database/dbaas/"):]
	parts := strings.Split(strings.Trim(rest, "/"), "/") // providers Aruba.Database dbaas {id} kind [name [grants [user]]]
	dbaasURI := p[:strings.Index(p, rest)] + "/" + strings.Join(parts[:4], "/")
	if f.items[dbaasURI] == nil {
		return fail(http.StatusNotFound, "", "DBaaS not found")
	}
	if method != http.MethodPost && method != http.MethodPut {
		return false // GET and DELETE: generic store
	}
	var key, parent string
	switch {
	case strings.HasSuffix(p, "/databases") || strings.HasSuffix(p, "/users"):
		key, _ = body["name"].(string)
		if key == "" {
			key, _ = body["username"].(string)
		}
		parent = p
	case strings.HasSuffix(p, "/grants"):
		parent = p
		db := strings.TrimSuffix(p, "/grants")
		if f.items[db] == nil {
			return fail(http.StatusNotFound, "", "database not found")
		}
		user, _ := asMap(body["user"])["username"].(string)
		if f.items[dbaasURI+"/users/"+user] == nil {
			return fail(http.StatusBadRequest, "user", "user not found: "+user)
		}
		key = user
		body["database"] = map[string]any{"name": db[strings.LastIndex(db, "/")+1:]}
	case method == http.MethodPut:
		if f.items[p] == nil {
			return fail(http.StatusNotFound, "", "Not Found")
		}
		for k, v := range body {
			f.items[p][k] = v
		}
		_ = json.NewEncoder(w).Encode(f.items[p])
		return true
	default:
		return false
	}
	delete(body, "password")
	body["creationDate"] = "2026-12-09T10:00:00Z"
	f.items[parent+"/"+key] = body
	w.WriteHeader(http.StatusCreated)
	_ = json.NewEncoder(w).Encode(body)
	return true
}

// dbaasUses reports whether the DBaaS references the network resource uri.
func dbaasUses(it map[string]any, uri string) bool {
	nw := asMap(asMap(it["properties"])["networking"])
	if asMap(nw["subnet"])["uri"] == uri || asMap(nw["securityGroup"])["uri"] == uri {
		return true
	}
	nics, _ := nw["networkInterfaces"].([]any)
	for _, x := range nics {
		if asMap(asMap(x)["elasticIp"])["uri"] == uri {
			return true
		}
	}
	return false
}

func dbaasConfig(baseURL, subnet, eips, flavor string, sg ...string) string {
	sgRef := "arubacloud_securitygroup.db.uri"
	if len(sg) > 0 {
		sgRef = sg[0]
	}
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

resource "arubacloud_subnet" "db" {
  name       = "db"
  project_id = local.project
  vpc_id     = arubacloud_vpc.prod.id
  cidr       = "10.20.50.0/24"
  router_uri = arubacloud_router.rtr.uri
}

resource "arubacloud_subnet" "db2" {
  name       = "db2"
  project_id = local.project
  vpc_id     = arubacloud_vpc.prod.id
  cidr       = "10.20.51.0/24"
  router_uri = arubacloud_router.rtr.uri
}

resource "arubacloud_securitygroup" "db" {
  name       = "sg-db"
  project_id = local.project
}

resource "arubacloud_securitygroup" "db2" {
  name       = "sg-db-2"
  project_id = local.project
}

resource "arubacloud_elasticip" "a" {
  name                 = "eip-db-a"
  project_id           = local.project
  internet_gateway_uri = arubacloud_internetgateway.igw.uri
}

resource "arubacloud_elasticip" "b" {
  name                 = "eip-db-b"
  project_id           = local.project
  internet_gateway_uri = arubacloud_internetgateway.igw.uri
}

resource "arubacloud_dbaas" "db" {
  name           = "db-orders"
  project_id     = local.project
  location       = "ITBG-Bergamo"
  zone           = "ITBG-1"
  engine_id      = "mysql-8.0"
  flavor         = %[4]q
  billing_period = "Hour"

  storage = { size_gb = 50 }

  network = {
    subnet_uri_ref         = %[2]s
    security_group_uri_ref = %[5]s
    elastic_ip_uri_refs    = %[3]s
  }
}

resource "arubacloud_database" "orders" {
  project_id = local.project
  dbaas_id   = arubacloud_dbaas.db.id
  name       = "orders"
}

resource "arubacloud_dbaasuser" "app" {
  project_id = local.project
  dbaas_id   = arubacloud_dbaas.db.id
  username   = "app"
  password   = "S3cret!Passw0rd"
}

resource "arubacloud_databasegrant" "app_orders" {
  project_id = local.project
  dbaas_id   = arubacloud_dbaas.db.id
  database   = arubacloud_database.orders.name
  user_id    = arubacloud_dbaasuser.app.username
  role       = "readwrite"
}

resource "arubacloud_databasebackup" "orders" {
  project_id     = local.project
  location       = "ITBG-Bergamo"
  zone           = "ITBG-1"
  dbaas_id       = arubacloud_dbaas.db.id
  database       = arubacloud_database.orders.name
  billing_period = "Hour"
}
`, baseURL, subnet, eips, flavor, sgRef)
}

func TestUnitDBaaSV2(t *testing.T) {
	f, srv := newFakeV2API(t)
	const db = "arubacloud_dbaas.db"
	const sub = "arubacloud_subnet.db.uri"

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
				// The same Elastic IP twice is rejected by the API.
				Config:      dbaasConfig(srv.URL, sub, "[arubacloud_elasticip.a.uri, arubacloud_elasticip.a.uri]", "DBO2A4"),
				ExpectError: regexp.MustCompile(`(?s)same Elastic IP`),
			},
			{
				Config: dbaasConfig(srv.URL, sub, "[arubacloud_elasticip.a.uri]", "DBO2A4"),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(db, "state", "Active"),
					resource.TestCheckResourceAttrPair(db, "network.vpc_uri", "arubacloud_vpc.prod", "uri"),
					resource.TestCheckResourceAttrPair(db, "network.subnet_uri_ref", "arubacloud_subnet.db", "uri"),
					resource.TestCheckResourceAttrPair(db, "network.elastic_ip_uri_refs.0", "arubacloud_elasticip.a", "uri"),
					resource.TestCheckResourceAttr(db, "network.private_ip", "10.20.50.31"),
					resource.TestCheckResourceAttr(db, "zone", "ITBG-1"),
					// Child resources (1.x schema, api-version 2.0) on the DBaaS 2.0.
					resource.TestCheckResourceAttr("arubacloud_database.orders", "name", "orders"),
					resource.TestCheckResourceAttrPair("arubacloud_database.orders", "dbaas_id", db, "id"),
					resource.TestCheckResourceAttr("arubacloud_dbaasuser.app", "username", "app"),
					resource.TestCheckResourceAttr("arubacloud_databasegrant.app_orders", "role", "readwrite"),
					resource.TestCheckResourceAttr("arubacloud_databasebackup.orders", "name", "orders-backup"),
				),
			},
			{
				// Two Elastic IPs (one per node) and another flavor: in place.
				Config: dbaasConfig(srv.URL, sub, "[arubacloud_elasticip.a.uri, arubacloud_elasticip.b.uri]", "DBO4A8"),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(db, plancheck.ResourceActionUpdate)},
				},
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(db, "network.elastic_ip_uri_refs.#", "2"),
					resource.TestCheckResourceAttr(db, "flavor", "DBO4A8"),
				),
			},
			{
				// No public exposure: in place, the Elastic IPs stay.
				Config: dbaasConfig(srv.URL, sub, "null", "DBO4A8"),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction(db, plancheck.ResourceActionUpdate),
						plancheck.ExpectResourceAction("arubacloud_elasticip.a", plancheck.ResourceActionNoop),
					},
				},
				Check: resource.TestCheckNoResourceAttr(db, "network.elastic_ip_uri_refs"),
			},
			{
				// Another security group: in place, the old group stays.
				Config: dbaasConfig(srv.URL, sub, "null", "DBO4A8", "arubacloud_securitygroup.db2.uri"),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction(db, plancheck.ResourceActionUpdate),
						plancheck.ExpectResourceAction("arubacloud_securitygroup.db", plancheck.ResourceActionNoop),
					},
				},
				Check: resource.TestCheckResourceAttrPair(db, "network.security_group_uri_ref", "arubacloud_securitygroup.db2", "uri"),
			},
			{
				ResourceName:            db,
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateIdFunc:       ImportIDFromAttrs(db, "project_id", "id"),
				ImportStateVerifyIgnore: []string{"timeout"},
			},
			{
				// Another subnet forces a new instance; the old subnet stays.
				Config: dbaasConfig(srv.URL, "arubacloud_subnet.db2.uri", "null", "DBO4A8", "arubacloud_securitygroup.db2.uri"),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction(db, plancheck.ResourceActionDestroyBeforeCreate),
						plancheck.ExpectResourceAction("arubacloud_subnet.db", plancheck.ResourceActionNoop),
						// The child resources follow the new DBaaS.
						plancheck.ExpectResourceAction("arubacloud_database.orders", plancheck.ResourceActionReplace),
						plancheck.ExpectResourceAction("arubacloud_dbaasuser.app", plancheck.ResourceActionReplace),
						plancheck.ExpectResourceAction("arubacloud_databasegrant.app_orders", plancheck.ResourceActionReplace),
						plancheck.ExpectResourceAction("arubacloud_databasebackup.orders", plancheck.ResourceActionReplace),
					},
				},
				Check: resource.TestCheckResourceAttr(db, "network.private_ip", "10.20.51.31"),
			},
		},
	})

	for _, l := range f.log {
		if !strings.HasSuffix(l, "v=2.0") {
			t.Errorf("request without api-version=2.0: %s", l)
		}
	}
}
