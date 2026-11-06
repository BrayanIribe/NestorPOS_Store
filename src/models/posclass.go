package models

import (
	"fmt"
	"strings"
	"time"

	"gorm.io/gorm"

	"nestorpos_store/src/textutil"
)

// Clasificaciones de Nestor POS tal como llegan del conector. npos tiene tres
// listas planas (departamentos —«secciones»—, familias y subfamilias) y cada
// producto apunta a una de cada una. El comercio elige cuál funciona como
// «departamento» de la tienda y cuál, opcionalmente, como «marca»; el filtro
// «Categoría» usa la que sobra (FacetKindFor). La tienda sigue leyendo
// departments/families/products.department_uuid: ProjectPosClasses los arma a
// partir de lo crudo, así cambiar la elección no necesita que npos reenvíe nada.
const (
	PosSection   = "section"
	PosFamily    = "family"
	PosSubfamily = "subfamily"
)

type PosClass struct {
	ID          uint   `gorm:"primaryKey"`
	TenantID    uint   `gorm:"uniqueIndex:ux_posclass,priority:1"`
	Kind        string `gorm:"size:12;uniqueIndex:ux_posclass,priority:2"`
	SyncUUID    string `gorm:"size:64;uniqueIndex:ux_posclass,priority:3"`
	Name        string `gorm:"size:160"`
	Description string `gorm:"type:text"`
	IsDisabled  bool
	Deleted     bool
	RowHash     string `gorm:"size:64"`
	UpdatedAt   time.Time
}

func ValidPosKind(k string) bool { return k == PosSection || k == PosFamily || k == PosSubfamily }

// FacetKindFor: la clasificación del filtro «Categoría» según la del departamento.
func FacetKindFor(dept string) string {
	switch dept {
	case PosFamily:
		return PosSubfamily
	case PosSubfamily:
		return PosFamily
	}
	return PosFamily
}

func posColumn(kind string) string {
	switch kind {
	case PosFamily:
		return "pos_family_uuid"
	case PosSubfamily:
		return "pos_subfamily_uuid"
	}
	return "pos_section_uuid"
}

func isManualSync(u string) bool { return strings.HasPrefix(u, "m-") }

// EnsurePosClasses: tiendas conectadas antes de que existiera lo crudo. Lo que hay
// hoy en departments/families/subfamilies salió tal cual de npos (departamento =
// sección, categoría = familia), así que se copia como crudo una sola vez.
func EnsurePosClasses(tx *gorm.DB, tenantID uint) error {
	var n int64
	if err := tx.Model(&PosClass{}).Where("tenant_id = ?", tenantID).Count(&n).Error; err != nil || n > 0 {
		return err
	}
	var np int64
	tx.Model(&Product{}).Where("tenant_id = ? AND source = ?", tenantID, "npos").Count(&np)
	if np == 0 {
		return nil
	}
	now := time.Now().UTC()
	var ds []Department
	tx.Where("tenant_id = ? AND sync_uuid NOT LIKE ?", tenantID, "m-%").Find(&ds)
	for _, d := range ds {
		if err := tx.Create(&PosClass{TenantID: tenantID, Kind: PosSection, SyncUUID: d.SyncUUID, Name: d.Name, Description: d.Description,
			IsDisabled: d.IsDisabled, Deleted: d.Deleted, RowHash: d.RowHash, UpdatedAt: now}).Error; err != nil {
			return err
		}
	}
	var fs []Family
	tx.Where("tenant_id = ? AND sync_uuid NOT LIKE ? AND IFNULL(department_uuid,'') = ''", tenantID, "m-%").Find(&fs)
	for _, f := range fs {
		if err := tx.Create(&PosClass{TenantID: tenantID, Kind: PosFamily, SyncUUID: f.SyncUUID, Name: f.Name,
			IsDisabled: f.IsDisabled, Deleted: f.Deleted, RowHash: f.RowHash, UpdatedAt: now}).Error; err != nil {
			return err
		}
	}
	var ss []Subfamily
	tx.Where("tenant_id = ?", tenantID).Find(&ss)
	for _, s := range ss {
		if err := tx.Create(&PosClass{TenantID: tenantID, Kind: PosSubfamily, SyncUUID: s.SyncUUID, Name: s.Name,
			IsDisabled: s.IsDisabled, Deleted: s.Deleted, RowHash: s.RowHash, UpdatedAt: now}).Error; err != nil {
			return err
		}
	}
	return tx.Exec(`UPDATE products SET pos_section_uuid = IFNULL(department_uuid,''), pos_family_uuid = IFNULL(family_uuid,''),
		pos_subfamily_uuid = IFNULL(subfamily_uuid,'') WHERE tenant_id = ? AND source = 'npos'
		AND IFNULL(pos_section_uuid,'') = '' AND IFNULL(pos_family_uuid,'') = '' AND IFNULL(pos_subfamily_uuid,'') = ''`, tenantID).Error
}

// ProjectPosClasses arma lo que lee la tienda a partir de lo crudo:
//   - departments: las clases de deptKind (las de otra clase que vinieron de npos
//     quedan borradas; las creadas en el gestor, «m-…», no se tocan),
//   - families: las de la clase del filtro (FacetKindFor),
//   - products (de npos): department_uuid, family_uuid y pos_brand.
//
// Sólo escribe lo que cambia, así que correrla tras cada lote del conector es barato.
func ProjectPosClasses(tx *gorm.DB, tenantID uint, deptKind, brandKind string) error {
	if !ValidPosKind(deptKind) {
		deptKind = PosSection
	}
	if err := EnsurePosClasses(tx, tenantID); err != nil {
		return err
	}
	facetKind := FacetKindFor(deptKind)
	if err := projectDepartments(tx, tenantID, deptKind); err != nil {
		return err
	}
	if err := projectFamilies(tx, tenantID, facetKind); err != nil {
		return err
	}
	brand := `''`
	if ValidPosKind(brandKind) {
		// kind y columna salen de listas cerradas, nunca del usuario.
		brand = fmt.Sprintf(`IFNULL((SELECT c.name FROM pos_classes c WHERE c.tenant_id = products.tenant_id AND c.kind = '%s'
			AND c.sync_uuid = products.%s AND c.deleted = 0), '')`, brandKind, posColumn(brandKind))
	}
	dc, fc := posColumn(deptKind), posColumn(facetKind)
	q := fmt.Sprintf(`UPDATE products SET department_uuid = IFNULL(%[1]s,''), family_uuid = IFNULL(%[2]s,''), pos_brand = %[3]s, updated_at = ?
		WHERE tenant_id = ? AND source = 'npos' AND (IFNULL(department_uuid,'') <> IFNULL(%[1]s,'') OR IFNULL(family_uuid,'') <> IFNULL(%[2]s,'')
		OR IFNULL(pos_brand,'') <> %[3]s)`, dc, fc, brand)
	return tx.Exec(q, time.Now().UTC(), tenantID).Error
}

func projectDepartments(tx *gorm.DB, tenantID uint, kind string) error {
	var cs []PosClass
	if err := tx.Where("tenant_id = ? AND kind = ?", tenantID, kind).Find(&cs).Error; err != nil {
		return err
	}
	var ds []Department
	tx.Where("tenant_id = ?", tenantID).Find(&ds)
	cur := map[string]Department{}
	for _, d := range ds {
		cur[d.SyncUUID] = d
	}
	in := map[string]bool{}
	for _, c := range cs {
		in[c.SyncUUID] = true
		d, ok := cur[c.SyncUUID]
		if ok {
			if d.Name != c.Name || d.Description != c.Description || d.IsDisabled != c.IsDisabled || d.Deleted != c.Deleted {
				if err := tx.Model(&Department{}).Where("id = ?", d.ID).Updates(map[string]any{"name": c.Name, "description": c.Description,
					"is_disabled": c.IsDisabled, "deleted": c.Deleted, "updated_at": time.Now().UTC()}).Error; err != nil {
					return err
				}
			}
			continue
		}
		slug, err := uniqueDepartmentSlug(tx, tenantID, textutil.Slugify(c.Name, 80))
		if err != nil {
			return err
		}
		if err := tx.Create(&Department{TenantID: tenantID, SyncUUID: c.SyncUUID, Slug: slug, Name: c.Name, Description: c.Description,
			IsDisabled: c.IsDisabled, Deleted: c.Deleted, RowHash: c.RowHash}).Error; err != nil {
			return err
		}
	}
	for _, d := range ds {
		if !in[d.SyncUUID] && !isManualSync(d.SyncUUID) && !d.Deleted {
			if err := tx.Model(&Department{}).Where("id = ?", d.ID).Updates(map[string]any{"deleted": true, "updated_at": time.Now().UTC()}).Error; err != nil {
				return err
			}
		}
	}
	return nil
}

func projectFamilies(tx *gorm.DB, tenantID uint, kind string) error {
	var cs []PosClass
	if err := tx.Where("tenant_id = ? AND kind = ?", tenantID, kind).Find(&cs).Error; err != nil {
		return err
	}
	var fs []Family
	tx.Where("tenant_id = ?", tenantID).Find(&fs)
	cur := map[string]Family{}
	for _, f := range fs {
		cur[f.SyncUUID] = f
	}
	in := map[string]bool{}
	for _, c := range cs {
		in[c.SyncUUID] = true
		f, ok := cur[c.SyncUUID]
		if ok {
			if f.Name != c.Name || f.IsDisabled != c.IsDisabled || f.Deleted != c.Deleted {
				if err := tx.Model(&Family{}).Where("id = ?", f.ID).Updates(map[string]any{"name": c.Name, "is_disabled": c.IsDisabled,
					"deleted": c.Deleted, "updated_at": time.Now().UTC()}).Error; err != nil {
					return err
				}
			}
			continue
		}
		if err := tx.Create(&Family{TenantID: tenantID, SyncUUID: c.SyncUUID, Name: c.Name, IsDisabled: c.IsDisabled,
			Deleted: c.Deleted, RowHash: c.RowHash}).Error; err != nil {
			return err
		}
	}
	for _, f := range fs {
		// Las familias del gestor (con departamento, «m-…») no vienen de npos.
		if !in[f.SyncUUID] && !isManualSync(f.SyncUUID) && f.DepartmentUUID == "" && !f.Deleted {
			if err := tx.Model(&Family{}).Where("id = ?", f.ID).Updates(map[string]any{"deleted": true, "updated_at": time.Now().UTC()}).Error; err != nil {
				return err
			}
		}
	}
	return nil
}

func uniqueDepartmentSlug(tx *gorm.DB, tenantID uint, base string) (string, error) {
	if base == "" {
		base = "departamento"
	}
	slug := base
	for i := 2; i < 200; i++ {
		var n int64
		if err := tx.Model(&Department{}).Where("tenant_id = ? AND slug = ?", tenantID, slug).Count(&n).Error; err != nil {
			return "", err
		}
		if n == 0 {
			return slug, nil
		}
		slug = fmt.Sprintf("%s-%d", base, i)
	}
	return base + "-" + fmt.Sprint(time.Now().UnixNano()%100000), nil
}
