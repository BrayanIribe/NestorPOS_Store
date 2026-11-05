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
		"potentialAction": map[string]any{"@type": "SearchAction", "target": pd.S.URL + "/search?q={search_term_string}", "query-input": "required name=search_term_string"},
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

// shippingLD — envío a domicilio con tarifa fija (si la tienda lo ofrece). Recoger
// en tienda no se declara como envío.
func shippingLD(pd *PageData) map[string]any {
	co := pd.Cfg.Checkout
	if !co.Delivery {
		return nil
	}
	return map[string]any{"@type": "OfferShippingDetails",
		"shippingRate":        map[string]any{"@type": "MonetaryAmount", "value": fmt.Sprintf("%.2f", float64(co.DeliveryFeeCents)/100), "currency": "MXN"},
		"shippingDestination": map[string]any{"@type": "DefinedRegion", "addressCountry": "MX"}}
}

// returnPolicyLD — la política que el comercio declaró en el gestor (Reseñas y SEO).
func returnPolicyLD(pd *PageData) map[string]any {
	days := pd.Cfg.SEO.ReturnDays
	switch {
	case days == 0:
		return nil
	case days < 0:
		return map[string]any{"@type": "MerchantReturnPolicy", "applicableCountry": "MX",
			"returnPolicyCategory": "https://schema.org/MerchantReturnNotPermitted"}
	}
	return map[string]any{"@type": "MerchantReturnPolicy", "applicableCountry": "MX",
		"returnPolicyCategory": "https://schema.org/MerchantReturnFiniteReturnWindow", "merchantReturnDays": days,
		"returnMethod": "https://schema.org/ReturnInStore"}
}

func productLD(pd *PageData, p *catalog.ProductView) map[string]any {
	avail := "https://schema.org/InStock"
	if !p.InStock {
		avail = "https://schema.org/OutOfStock"
	}
	offer := map[string]any{"@type": "Offer", "priceCurrency": "MXN", "price": fmt.Sprintf("%.2f", float64(p.PriceCents)/100),
		"availability": avail, "url": pd.S.URL + p.URL, "itemCondition": "https://schema.org/NewCondition",
		"seller": map[string]any{"@type": "Organization", "name": pd.S.Name}}
	if p.OfferEnds != "" && p.CompareCents > 0 {
		offer["priceValidUntil"] = p.OfferEnds // el precio de oferta tiene fecha de fin
	}
	if sd := shippingLD(pd); sd != nil {
		offer["shippingDetails"] = sd
	}
	if rp := returnPolicyLD(pd); rp != nil {
		offer["hasMerchantReturnPolicy"] = rp
	}
	ld := map[string]any{
		"@context": "https://schema.org", "@type": "Product", "name": p.Name, "sku": p.SKU, "offers": offer,
	}
	if p.Brand != "" {
		ld["brand"] = map[string]any{"@type": "Brand", "name": p.Brand}
	}
	// Estrellas: SÓLO reseñas publicadas de compradores verificados (models.Review).
	if p.ShowRating {
		ld["aggregateRating"] = map[string]any{"@type": "AggregateRating", "ratingValue": fmt.Sprintf("%.1f", p.RatingAvg),
			"reviewCount": p.RatingCount, "bestRating": "5", "worstRating": "1"}
		var rs []map[string]any
		for i, r := range p.Reviews {
			if i == 5 {
				break
			}
			rv := map[string]any{"@type": "Review", "datePublished": r.DateISO,
				"reviewRating": map[string]any{"@type": "Rating", "ratingValue": r.Rating, "bestRating": "5", "worstRating": "1"},
				"author":       map[string]any{"@type": "Person", "name": r.Author}}
			if r.Body != "" {
				rv["reviewBody"] = r.Body
			}
			rs = append(rs, rv)
		}
		if len(rs) > 0 {
			ld["review"] = rs
		}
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
