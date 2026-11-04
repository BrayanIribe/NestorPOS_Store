package storefront

import (
	"fmt"

	"nestorpos_store/src/catalog"
)

// Datos estructurados (schema.org) — lo que hace que Google muestre precio,
// existencia y migas de pan en el resultado. Tony los tiene en su ficha (Product +
// BreadcrumbList + FAQPage); aquí salen automáticos para cualquier tienda.
//
// NUNCA el costo: no viaja a ninguna superficie pública (contrato de integración §8.5).

func organizationLD(pd *PageData) map[string]any {
	org := map[string]any{"@context": "https://schema.org", "@type": "Store", "name": pd.S.Name, "url": pd.S.URL}
	if pd.S.LogoURL != "" {
		org["logo"] = absURL(pd.S.URL, pd.S.LogoURL)
		org["image"] = absURL(pd.S.URL, pd.S.LogoURL)
	}
	if pd.S.Contact.Phone != "" {
		org["telephone"] = pd.S.Contact.Phone
	}
	if pd.S.Contact.Address != "" {
		org["address"] = map[string]any{"@type": "PostalAddress", "streetAddress": pd.S.Contact.Address, "addressCountry": "MX"}
	}
	return org
}

func websiteLD(pd *PageData) map[string]any {
	return map[string]any{
		"@context": "https://schema.org", "@type": "WebSite", "name": pd.S.Name, "url": pd.S.URL,
		"potentialAction": map[string]any{"@type": "SearchAction", "target": pd.S.URL + "/buscar?q={search_term_string}", "query-input": "required name=search_term_string"},
	}
}

func breadcrumbLD(pd *PageData) map[string]any {
	items := []map[string]any{}
	for i, c := range pd.Crumbs {
		it := map[string]any{"@type": "ListItem", "position": i + 1, "name": c.Name}
		if c.URL != "" {
			it["item"] = pd.S.URL + c.URL
		}
		items = append(items, it)
	}
	return map[string]any{"@context": "https://schema.org", "@type": "BreadcrumbList", "itemListElement": items}
}

func productLD(pd *PageData, p *catalog.ProductView) map[string]any {
	avail := "https://schema.org/InStock"
	if !p.InStock {
		avail = "https://schema.org/OutOfStock"
	}
	ld := map[string]any{
		"@context": "https://schema.org", "@type": "Product", "name": p.Name, "sku": p.SKU,
		"offers": map[string]any{"@type": "Offer", "priceCurrency": "MXN", "price": fmt.Sprintf("%.2f", float64(p.PriceCents)/100),
			"availability": avail, "url": pd.S.URL + p.URL, "seller": map[string]any{"@type": "Organization", "name": pd.S.Name}},
	}
	if p.Description != "" {
		ld["description"] = p.Description
	}
	if p.ImageLg != "" {
		ld["image"] = absURL(pd.S.URL, p.ImageLg)
	}
	if len(p.Barcode) == 13 || len(p.Barcode) == 12 || len(p.Barcode) == 8 {
		ld["gtin"] = p.Barcode
	}
	if p.DeptName != "" {
		ld["category"] = p.DeptName
	}
	return ld
}
