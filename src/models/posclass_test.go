package models

import (
	"os"
	"path/filepath"
	"testing"
)

func TestMain(m *testing.M) {
	dir, _ := os.MkdirTemp("", "nstore-models-*")
	os.Setenv("STORE_DB_DRIVER", "sqlite")
	os.Setenv("STORE_DB_DSN", "file:"+filepath.Join(dir, "t.db")+"?_pragma=busy_timeout(5000)")
	code := m.Run()
	os.RemoveAll(dir)
	os.Exit(code)
}

// Departamento = familias, marca = departamentos de npos; luego de regreso. Lo
// creado en el gestor («m-…») no se toca, y la marca escrita a mano gana.
func TestProjectPosClasses(t *testing.T) {
	db := DB()
	const tid = 77
	for _, c := range []PosClass{
		{TenantID: tid, Kind: PosSection, SyncUUID: "s1", Name: "Dulces"},
		{TenantID: tid, Kind: PosFamily, SyncUUID: "f1", Name: "Ricolino"},
		{TenantID: tid, Kind: PosSubfamily, SyncUUID: "u1", Name: "Paletas"},
	} {
		if err := db.Create(&c).Error; err != nil {
			t.Fatal(err)
		}
	}
	db.Create(&Department{TenantID: tid, SyncUUID: "m-1", Slug: "manual", Name: "Hecho a mano"})
	db.Create(&Product{TenantID: tid, SyncUUID: "p1", Slug: "p1", Name: "P1", Source: "npos", PosSectionUUID: "s1", PosFamilyUUID: "f1", PosSubfamilyUUID: "u1"})
	db.Create(&Product{TenantID: tid, SyncUUID: "p2", Slug: "p2", Name: "P2", Source: "npos", PosSectionUUID: "s1", PosFamilyUUID: "f1", Brand: "Mía"})

	get := func(uuid string) Product {
		var p Product
		db.Where("tenant_id = ? AND sync_uuid = ?", tid, uuid).First(&p)
		return p
	}
	live := func() map[string]bool {
		var ds []Department
		db.Where("tenant_id = ? AND deleted = ?", tid, false).Find(&ds)
		out := map[string]bool{}
		for _, d := range ds {
			out[d.SyncUUID] = true
		}
		return out
	}

	if err := ProjectPosClasses(db, tid, PosFamily, PosSection); err != nil {
		t.Fatal(err)
	}
	p1, p2 := get("p1"), get("p2")
	if p1.DepartmentUUID != "f1" || p1.FamilyUUID != "u1" || p1.EffectiveBrand() != "Dulces" {
		t.Fatalf("p1 con familias: %+v", p1)
	}
	if p2.EffectiveBrand() != "Mía" {
		t.Fatalf("la marca a mano debe ganar: %q", p2.EffectiveBrand())
	}
	if d := live(); !d["f1"] || !d["m-1"] || d["s1"] {
		t.Fatalf("departamentos con familias: %v", d)
	}

	if err := ProjectPosClasses(db, tid, PosSection, ""); err != nil {
		t.Fatal(err)
	}
	p1 = get("p1")
	if p1.DepartmentUUID != "s1" || p1.FamilyUUID != "f1" || p1.EffectiveBrand() != "" {
		t.Fatalf("p1 de regreso: %+v", p1)
	}
	if d := live(); !d["s1"] || !d["m-1"] || d["f1"] {
		t.Fatalf("departamentos de regreso: %v", d)
	}
}
