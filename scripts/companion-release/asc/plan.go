package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/url"
	"slices"
	"strconv"
	"strings"
)

type change struct {
	section string
	lines   []string
	apply   func(ctx context.Context) error
}

var errNoVersion = errors.New("no version")

type planner struct {
	c          *client
	s          store
	shotsDir   string
	contact    map[string]any
	app        *resource
	appInfo    *resource
	infoExtra  []resource
	version    *resource
	versionLoc *resource
	changes    []change
	notes      []string
}

func (p *planner) build(ctx context.Context, create bool) error {
	err := p.locate(ctx, create)
	if errors.Is(err, errNoVersion) {
		p.add("version "+p.s.Version, []string{"none → " + p.s.Version + ", released after approval"}, func(context.Context) error {
			return errors.New("apply creates the version before it plans")
		})
		p.notes = append(p.notes, "a new version copies the texts, screenshots and App Review details of the last one; "+
			"run plan again after apply to see what else differs")
		return nil
	}
	if err != nil {
		return err
	}
	sections := []func(context.Context) error{
		p.appDetails,
		p.appInfoLocalization,
		p.categories,
		p.ageRating,
		p.versionDetails,
		p.versionLocalization,
		p.reviewDetail,
		p.price,
		p.availability,
		p.screenshots,
		p.attachedBuild,
	}
	for _, section := range sections {
		if err := section(ctx); err != nil {
			return err
		}
	}
	return nil
}

func (p *planner) print(w io.Writer) {
	state := "new"
	if p.version != nil {
		state = p.version.str("appVersionState")
	}
	fmt.Fprintf(w, "app %s (%s), version %s %s\n", p.app.str("name"), p.app.ID, p.s.Version, state)
	if len(p.changes) == 0 {
		fmt.Fprintln(w, "no changes")
	}
	for _, ch := range p.changes {
		fmt.Fprintf(w, "change %s\n", ch.section)
		for _, line := range ch.lines {
			fmt.Fprintf(w, "    %s\n", line)
		}
	}
	for _, note := range p.notes {
		fmt.Fprintf(w, "note: %s\n", note)
	}
}

func (p *planner) apply(ctx context.Context, w io.Writer) error {
	var errs []error
	for _, ch := range p.changes {
		if err := ch.apply(ctx); err != nil {
			fmt.Fprintf(w, "failed %s: %v\n", ch.section, err)
			errs = append(errs, fmt.Errorf("%s: %w", ch.section, err))
			continue
		}
		fmt.Fprintf(w, "applied %s\n", ch.section)
	}
	fmt.Fprintf(w, "%d of %d changes applied\n", len(p.changes)-len(errs), len(p.changes))
	return errors.Join(errs...)
}

func (p *planner) locate(ctx context.Context, create bool) error {
	if err := p.findVersion(ctx, create); err != nil {
		return err
	}
	infos, included, err := p.c.all(ctx, "/v1/apps/"+p.app.ID+"/appInfos?include=ageRatingDeclaration")
	if err != nil {
		return err
	}
	for i := range infos {
		if state := infos[i].str("state"); state != "READY_FOR_DISTRIBUTION" && state != "REPLACED_WITH_NEW_INFO" {
			p.appInfo = &infos[i]
		}
	}
	if p.appInfo == nil {
		return errors.New("no editable app info")
	}
	p.infoExtra = included
	locs, _, err := p.c.all(ctx, "/v1/appStoreVersions/"+p.version.ID+"/appStoreVersionLocalizations")
	if err != nil {
		return err
	}
	p.versionLoc = findLocale(locs, p.s.Locale)
	if p.versionLoc == nil {
		return fmt.Errorf("version %s has no %s localization", p.s.Version, p.s.Locale)
	}
	return nil
}

func (p *planner) findApp(ctx context.Context) error {
	apps, _, err := p.c.all(ctx, "/v1/apps?filter[bundleId]="+url.QueryEscape(p.s.BundleID))
	if err != nil {
		return err
	}
	if len(apps) == 0 {
		return fmt.Errorf("no app with bundle id %s", p.s.BundleID)
	}
	p.app = &apps[0]
	return nil
}

func (p *planner) findVersion(ctx context.Context, create bool) error {
	if err := p.findApp(ctx); err != nil {
		return err
	}
	versions, _, err := p.c.all(ctx, "/v1/apps/"+p.app.ID+"/appStoreVersions?filter[platform]=IOS&filter[versionString]="+
		url.QueryEscape(p.s.Version))
	if err != nil {
		return err
	}
	if len(versions) > 0 {
		p.version = &versions[0]
		return nil
	}
	if !create {
		return fmt.Errorf("no iOS version %s; apply creates it: %w", p.s.Version, errNoVersion)
	}
	v, err := p.c.send(ctx, "POST", "/v1/appStoreVersions", map[string]any{"data": map[string]any{
		"type":          "appStoreVersions",
		"attributes":    map[string]any{"platform": "IOS", "versionString": p.s.Version, "releaseType": "AFTER_APPROVAL"},
		"relationships": map[string]any{"app": ref("apps", p.app.ID)},
	}})
	if err != nil {
		return err
	}
	if v == nil {
		return fmt.Errorf("version %s: App Store Connect returned no version", p.s.Version)
	}
	p.version = v
	p.notes = append(p.notes, "version "+p.s.Version+" created, released after approval")
	return nil
}

func (p *planner) appDetails(context.Context) error {
	p.patch("app", p.app, map[string]any{"contentRightsDeclaration": p.s.ContentRightsDeclaration})
	return nil
}

func (p *planner) appInfoLocalization(ctx context.Context) error {
	locs, _, err := p.c.all(ctx, "/v1/appInfos/"+p.appInfo.ID+"/appInfoLocalizations")
	if err != nil {
		return err
	}
	loc := findLocale(locs, p.s.Locale)
	if loc == nil {
		return fmt.Errorf("app info has no %s localization", p.s.Locale)
	}
	p.patch("app info "+p.s.Locale, loc, map[string]any{
		"name":             p.s.Name,
		"subtitle":         p.s.Subtitle,
		"privacyPolicyUrl": p.s.PrivacyPolicyURL,
	})
	return nil
}

func (p *planner) categories(ctx context.Context) error {
	primary, _, err := p.c.one(ctx, "/v1/appInfos/"+p.appInfo.ID+"/primaryCategory")
	if err != nil {
		return err
	}
	secondary, _, err := p.c.one(ctx, "/v1/appInfos/"+p.appInfo.ID+"/secondaryCategory")
	if err != nil {
		return err
	}
	cur := map[string]any{"primaryCategory": idOf(primary), "secondaryCategory": idOf(secondary)}
	want := map[string]any{"primaryCategory": p.s.PrimaryCategory, "secondaryCategory": p.s.SecondaryCategory}
	changed := changedAttrs(cur, want)
	if len(changed) == 0 {
		return nil
	}
	p.add("categories", diffLines(cur, changed), func(ctx context.Context) error {
		_, err := p.c.send(ctx, "PATCH", "/v1/appInfos/"+p.appInfo.ID, map[string]any{"data": map[string]any{
			"type": "appInfos",
			"id":   p.appInfo.ID,
			"relationships": map[string]any{
				"primaryCategory":   ref("appCategories", p.s.PrimaryCategory),
				"secondaryCategory": optionalRef("appCategories", p.s.SecondaryCategory),
			},
		}})
		return err
	})
	return nil
}

func (p *planner) ageRating(context.Context) error {
	id := p.appInfo.rel("ageRatingDeclaration")
	var decl *resource
	for i := range p.infoExtra {
		if p.infoExtra[i].Type == "ageRatingDeclarations" && p.infoExtra[i].ID == id {
			decl = &p.infoExtra[i]
		}
	}
	if decl == nil {
		return errors.New("app info has no age rating declaration")
	}
	for _, key := range slices.Sorted(maps.Keys(decl.Attributes)) {
		if _, ok := p.s.AgeRating[key]; !ok {
			p.notes = append(p.notes, "age rating: store.json has no answer for "+key)
		}
	}
	p.patch("age rating", decl, p.s.AgeRating)
	return nil
}

func (p *planner) versionDetails(context.Context) error {
	p.patch("version "+p.s.Version, p.version, map[string]any{"copyright": p.s.Copyright})
	return nil
}

func (p *planner) versionLocalization(context.Context) error {
	want := map[string]any{
		"description":     p.s.Description,
		"keywords":        p.s.Keywords,
		"promotionalText": p.s.PromotionalText,
		"supportUrl":      p.s.SupportURL,
		"marketingUrl":    p.s.MarketingURL,
	}
	if p.s.WhatsNew != "" {
		want["whatsNew"] = p.s.WhatsNew
	}
	p.patch("version "+p.s.Version+" "+p.s.Locale, p.versionLoc, want)
	return nil
}

func (p *planner) reviewDetail(ctx context.Context) error {
	detail, _, err := p.c.one(ctx, "/v1/appStoreVersions/"+p.version.ID+"/appStoreReviewDetail")
	if err != nil {
		return err
	}
	want := map[string]any{"notes": p.s.Review.Notes, "demoAccountRequired": p.s.Review.DemoAccountRequired}
	maps.Copy(want, p.contact)
	var missing []string
	for _, attr := range []string{"contactFirstName", "contactLastName", "contactPhone", "contactEmail"} {
		if _, ok := p.contact[attr]; !ok {
			missing = append(missing, attr)
		}
	}
	if len(missing) > 0 {
		p.notes = append(p.notes, "review contact: "+strings.Join(missing, ", ")+" left as is (ASC_CONTACT_* env empty)")
	}
	if detail != nil {
		p.patch("review details", detail, want)
		return nil
	}
	if len(missing) > 0 {
		p.notes = append(p.notes, "review details: App Store Connect creates them only with a contact name and phone; "+
			"enter those in App Review Information by hand, then run apply again")
		return nil
	}
	p.add("review details", diffLines(nil, want), func(ctx context.Context) error {
		_, err := p.c.send(ctx, "POST", "/v1/appStoreReviewDetails", map[string]any{"data": map[string]any{
			"type":          "appStoreReviewDetails",
			"attributes":    want,
			"relationships": map[string]any{"appStoreVersion": ref("appStoreVersions", p.version.ID)},
		}})
		return err
	})
	return nil
}

func (p *planner) price(ctx context.Context) error {
	base, _, err := p.c.one(ctx, "/v1/appPriceSchedules/"+p.app.ID+"/baseTerritory")
	if err != nil {
		return err
	}
	prices, included, err := p.c.all(ctx, "/v1/appPriceSchedules/"+p.app.ID+"/manualPrices?include=appPricePoint")
	if err != nil {
		return err
	}
	want, err := strconv.ParseFloat(p.s.Price.CustomerPrice, 64)
	if err != nil {
		return fmt.Errorf("price: %w", err)
	}
	points := make([]string, 0, len(prices))
	for _, price := range prices {
		points = append(points, customerPrice(included, price.rel("appPricePoint")))
	}
	if idOf(base) == p.s.Price.BaseTerritory && len(points) > 0 && allPrices(points, want) {
		return nil
	}
	current := "none"
	if len(points) > 0 {
		current = strings.Join(points, ", ")
	}
	line := fmt.Sprintf("base %s, price %s → base %s, price %s", show(idOf(base)), current, p.s.Price.BaseTerritory,
		p.s.Price.CustomerPrice)
	p.add("price", []string{line}, func(ctx context.Context) error {
		point, err := p.pricePoint(ctx, want)
		if err != nil {
			return err
		}
		_, err = p.c.send(ctx, "POST", "/v1/appPriceSchedules", map[string]any{
			"data": map[string]any{
				"type": "appPriceSchedules",
				"relationships": map[string]any{
					"app":           ref("apps", p.app.ID),
					"baseTerritory": ref("territories", p.s.Price.BaseTerritory),
					"manualPrices": map[string]any{"data": []any{
						map[string]any{"type": "appPrices", "id": "${price}"},
					}},
				},
			},
			"included": []any{map[string]any{
				"type":          "appPrices",
				"id":            "${price}",
				"attributes":    map[string]any{"startDate": nil},
				"relationships": map[string]any{"appPricePoint": ref("appPricePoints", point)},
			}},
		})
		return err
	})
	return nil
}

func (p *planner) pricePoint(ctx context.Context, want float64) (string, error) {
	points, _, err := p.c.all(ctx, "/v1/apps/"+p.app.ID+"/appPricePoints?limit=200&filter[territory]="+
		url.QueryEscape(p.s.Price.BaseTerritory))
	if err != nil {
		return "", err
	}
	for _, point := range points {
		if v, err := strconv.ParseFloat(point.str("customerPrice"), 64); err == nil && v == want {
			return point.ID, nil
		}
	}
	return "", fmt.Errorf("no price point %s in %s", p.s.Price.CustomerPrice, p.s.Price.BaseTerritory)
}

func (p *planner) availability(ctx context.Context) error {
	if !p.s.AllTerritories {
		return nil
	}
	avail, _, err := p.c.one(ctx, "/v1/apps/"+p.app.ID+"/appAvailabilityV2")
	if err != nil {
		return err
	}
	if avail == nil {
		return p.createAvailability(ctx)
	}
	if v, ok := avail.Attributes["availableInNewTerritories"].(bool); ok && !v {
		p.notes = append(p.notes, "availability: available in new territories is off; turn it on in Pricing and Availability")
	}
	items, _, err := p.c.all(ctx, "/v2/appAvailabilities/"+avail.ID+"/territoryAvailabilities?limit=200&include=territory")
	if err != nil {
		return err
	}
	var wrong []resource
	var open, shut []string
	for _, item := range items {
		v, _ := item.Attributes["available"].(bool)
		want := p.s.available(item.rel("territory"))
		if v == want {
			continue
		}
		wrong = append(wrong, item)
		if want {
			open = append(open, item.rel("territory"))
		} else {
			shut = append(shut, item.rel("territory"))
		}
	}
	if len(wrong) == 0 {
		return nil
	}
	var lines []string
	if len(open) > 0 {
		lines = append(lines, "open "+strings.Join(open, ", "))
	}
	if len(shut) > 0 {
		lines = append(lines, "close "+strings.Join(shut, ", "))
	}
	p.add("availability", lines, func(ctx context.Context) error {
		for _, item := range wrong {
			_, err := p.c.send(ctx, "PATCH", "/v1/territoryAvailabilities/"+item.ID, map[string]any{"data": map[string]any{
				"type":       "territoryAvailabilities",
				"id":         item.ID,
				"attributes": map[string]any{"available": p.s.available(item.rel("territory"))},
			}})
			if err != nil {
				return err
			}
		}
		return nil
	})
	return nil
}

func (p *planner) createAvailability(ctx context.Context) error {
	territories, _, err := p.c.all(ctx, "/v1/territories?limit=200")
	if err != nil {
		return err
	}
	line := fmt.Sprintf("none → all %d territories, available in new territories", len(territories))
	if len(p.s.ExcludedTerritories) > 0 {
		line = fmt.Sprintf("none → all %d territories but %s, available in new territories", len(territories), strings.Join(p.s.ExcludedTerritories, ", "))
	}
	p.add("availability", []string{line}, func(ctx context.Context) error {
		refs := make([]any, 0, len(territories))
		included := make([]any, 0, len(territories))
		for _, t := range territories {
			local := "${" + t.ID + "}"
			refs = append(refs, map[string]any{"type": "territoryAvailabilities", "id": local})
			included = append(included, map[string]any{
				"type":          "territoryAvailabilities",
				"id":            local,
				"attributes":    map[string]any{"available": p.s.available(t.ID), "releaseDate": nil, "preOrderEnabled": false},
				"relationships": map[string]any{"territory": ref("territories", t.ID)},
			})
		}
		_, err := p.c.send(ctx, "POST", "/v2/appAvailabilities", map[string]any{
			"data": map[string]any{
				"type":       "appAvailabilities",
				"attributes": map[string]any{"availableInNewTerritories": true},
				"relationships": map[string]any{
					"app":                     ref("apps", p.app.ID),
					"territoryAvailabilities": map[string]any{"data": refs},
				},
			},
			"included": included,
		})
		return err
	})
	return nil
}

func (p *planner) attachedBuild(ctx context.Context) error {
	b, _, err := p.c.one(ctx, "/v1/appStoreVersions/"+p.version.ID+"/build")
	if err != nil {
		return err
	}
	if b == nil {
		p.notes = append(p.notes, "build: none attached to version "+p.s.Version+"; run the build command after the upload is processed")
		return nil
	}
	p.notes = append(p.notes, "build: "+b.str("version")+" attached ("+b.str("processingState")+")")
	return nil
}

func (p *planner) patch(section string, r *resource, want map[string]any) {
	changed := changedAttrs(r.Attributes, want)
	if len(changed) == 0 {
		return
	}
	p.add(section, diffLines(r.Attributes, changed), func(ctx context.Context) error {
		_, err := p.c.send(ctx, "PATCH", "/v1/"+r.Type+"/"+r.ID, map[string]any{"data": map[string]any{
			"type":       r.Type,
			"id":         r.ID,
			"attributes": changed,
		}})
		return err
	})
}

func (p *planner) add(section string, lines []string, apply func(context.Context) error) {
	p.changes = append(p.changes, change{section: section, lines: lines, apply: apply})
}

func runBuild(ctx context.Context, p *planner, number string, w io.Writer) error {
	if err := p.findVersion(ctx, false); err != nil {
		return err
	}
	builds, _, err := p.c.all(ctx, "/v1/builds?filter[app]="+p.app.ID+"&filter[version]="+url.QueryEscape(number)+
		"&filter[preReleaseVersion.platform]=IOS")
	if err != nil {
		return err
	}
	if len(builds) == 0 {
		return fmt.Errorf("no iOS build %s", number)
	}
	b := builds[0]
	if state := b.str("processingState"); state != "VALID" {
		return fmt.Errorf("build %s is %s, not VALID", number, state)
	}
	_, err = p.c.send(ctx, "PATCH", "/v1/appStoreVersions/"+p.version.ID+"/relationships/build", ref("builds", b.ID))
	if err != nil {
		return err
	}
	fmt.Fprintf(w, "build %s attached to version %s\n", number, p.s.Version)
	return nil
}

func findLocale(items []resource, locale string) *resource {
	for i := range items {
		if items[i].str("locale") == locale {
			return &items[i]
		}
	}
	return nil
}

func idOf(r *resource) any {
	if r == nil {
		return nil
	}
	return r.ID
}

func customerPrice(included []resource, pointID string) string {
	for _, r := range included {
		if r.Type == "appPricePoints" && r.ID == pointID {
			return r.str("customerPrice")
		}
	}
	return "?"
}

func allPrices(points []string, want float64) bool {
	for _, part := range points {
		v, err := strconv.ParseFloat(part, 64)
		if err != nil || v != want {
			return false
		}
	}
	return true
}

func changedAttrs(cur, want map[string]any) map[string]any {
	changed := make(map[string]any, len(want))
	for key, value := range want {
		if !same(cur[key], value) {
			changed[key] = value
		}
	}
	return changed
}

func diffLines(cur, want map[string]any) []string {
	lines := make([]string, 0, len(want))
	for _, key := range slices.Sorted(maps.Keys(want)) {
		lines = append(lines, fmt.Sprintf("%s: %s → %s", key, show(cur[key]), show(want[key])))
	}
	return lines
}

func same(a, b any) bool {
	if a == nil {
		a = ""
	}
	if b == nil {
		b = ""
	}
	return fmt.Sprint(a) == fmt.Sprint(b)
}

func show(v any) string {
	s, ok := v.(string)
	if v == nil || ok && s == "" {
		return "—"
	}
	if !ok {
		return fmt.Sprint(v)
	}
	runes := []rune(s)
	if len(runes) > 60 {
		s = string(runes[:60]) + "…"
	}
	return strconv.Quote(s)
}
