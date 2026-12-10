package tool

import (
	"os"
	"strings"
	"testing"

	"github.com/aloki-alok/mctop/internal/gen/openapi"
)

func petstore(t *testing.T) *openapi.Document {
	t.Helper()
	data, err := os.ReadFile("../../../examples/petstore/openapi.yaml")
	if err != nil {
		t.Fatal(err)
	}
	doc, err := openapi.Load(data)
	if err != nil {
		t.Fatal(err)
	}
	return doc
}

func TestGroupsMakeOneToolPerResource(t *testing.T) {
	groups := Groups(Defs(petstore(t), false, Filter{}))
	if len(groups) != 1 || groups[0].Name != "pets" {
		t.Fatalf("groups = %+v, want one named pets", groups)
	}
	g := groups[0]
	for _, action := range []string{"listPets", "createPet", "getPet"} {
		if _, ok := g.Actions[action]; !ok {
			t.Errorf("missing action %s", action)
		}
		if !strings.Contains(g.Description, action) {
			t.Errorf("description does not list %s:\n%s", action, g.Description)
		}
	}
	if !strings.Contains(g.Description, "petId (string, required)") || !strings.Contains(g.Description, "limit") {
		t.Errorf("description should name each action's arguments:\n%s", g.Description)
	}
	enum := g.InputSchema["properties"].(map[string]any)["action"].(map[string]any)["enum"].([]string)
	if strings.Join(enum, ",") != "createPet,getPet,listPets" {
		t.Errorf("action enum = %v", enum)
	}
	if g.ReadOnly {
		t.Error("a group with createPet is not read-only")
	}
}

func TestGroupsFallBackToThePathAndStayReadOnly(t *testing.T) {
	doc := &openapi.Document{Operations: []openapi.Operation{
		{OperationID: "listOrders", Method: "GET", Path: "/v1/orders"},
		{OperationID: "getOrder", Method: "GET", Path: "/v1/orders/{id}", Parameters: []openapi.Parameter{{Name: "id", In: "path", Required: true, Schema: map[string]any{"type": "string"}}}},
		{OperationID: "health", Method: "GET", Path: "/health"},
	}}
	groups := Groups(Defs(doc, false, Filter{}))
	if len(groups) != 2 || groups[0].Name != "health" || groups[1].Name != "orders" || len(groups[1].Actions) != 2 || !groups[1].ReadOnly {
		t.Fatalf("groups = %+v, want health and a read-only orders with 2 actions", groups)
	}
}

func TestGroupDescriptionCarriesArgumentTypesAndHints(t *testing.T) {
	g := Groups(Defs(petstore(t), false, Filter{}))[0]
	if strings.Contains(g.Description, "Location:") {
		t.Errorf("internal location notes leaked into the description:\n%s", g.Description)
	}
	for _, want := range []string{"name (string, required): the pet's name", "species (string): dog, cat, etc.", "limit (integer)"} {
		if !strings.Contains(g.Description, want) {
			t.Errorf("description missing %q:\n%s", want, g.Description)
		}
	}
}
