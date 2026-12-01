package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"slices"
	"unicode/utf8"
)

type store struct {
	BundleID                 string         `json:"bundleId"`
	Locale                   string         `json:"locale"`
	Version                  string         `json:"version"`
	Name                     string         `json:"name"`
	Subtitle                 string         `json:"subtitle"`
	PrivacyPolicyURL         string         `json:"privacyPolicyUrl"`
	PrimaryCategory          string         `json:"primaryCategory"`
	SecondaryCategory        string         `json:"secondaryCategory"`
	ContentRightsDeclaration string         `json:"contentRightsDeclaration"`
	Copyright                string         `json:"copyright"`
	Description              string         `json:"description"`
	Keywords                 string         `json:"keywords"`
	PromotionalText          string         `json:"promotionalText"`
	SupportURL               string         `json:"supportUrl"`
	MarketingURL             string         `json:"marketingUrl"`
	WhatsNew                 string         `json:"whatsNew"`
	Review                   reviewInfo     `json:"review"`
	Price                    priceInfo      `json:"price"`
	AllTerritories           bool           `json:"allTerritories"`
	ExcludedTerritories      []string       `json:"excludedTerritories"`
	AgeRating                map[string]any `json:"ageRating"`
}

type reviewInfo struct {
	Notes               string `json:"notes"`
	DemoAccountRequired bool   `json:"demoAccountRequired"`
}

type priceInfo struct {
	BaseTerritory string `json:"baseTerritory"`
	CustomerPrice string `json:"customerPrice"`
}

func loadStore(path string) (store, error) {
	var s store
	data, err := os.ReadFile(path)
	if err != nil {
		return s, err
	}
	if err := json.Unmarshal(data, &s); err != nil {
		return s, fmt.Errorf("parse %s: %w", path, err)
	}
	return s, s.validate()
}

func (s store) validate() error {
	limits := []struct {
		field string
		value string
		max   int
	}{
		{field: "name", value: s.Name, max: 30},
		{field: "subtitle", value: s.Subtitle, max: 30},
		{field: "keywords", value: s.Keywords, max: 100},
		{field: "promotionalText", value: s.PromotionalText, max: 170},
		{field: "description", value: s.Description, max: 4000},
		{field: "whatsNew", value: s.WhatsNew, max: 4000},
		{field: "review.notes", value: s.Review.Notes, max: 4000},
	}
	var errs []error
	for _, r := range []struct{ field, value string }{
		{"bundleId", s.BundleID},
		{"version", s.Version},
		{"locale", s.Locale},
	} {
		if r.value == "" {
			errs = append(errs, fmt.Errorf("store %s is required", r.field))
		}
	}
	if !s.AllTerritories && len(s.ExcludedTerritories) > 0 {
		errs = append(errs, errors.New("store excludedTerritories needs allTerritories true"))
	}
	for _, l := range limits {
		if n := utf8.RuneCountInString(l.value); n > l.max {
			errs = append(errs, fmt.Errorf("store %s has %d characters, App Store Connect allows %d", l.field, n, l.max))
		}
	}
	return errors.Join(errs...)
}

func contactFromEnv() map[string]any {
	fields := map[string]string{
		"contactFirstName": "ASC_CONTACT_FIRST",
		"contactLastName":  "ASC_CONTACT_LAST",
		"contactPhone":     "ASC_CONTACT_PHONE",
		"contactEmail":     "ASC_CONTACT_EMAIL",
	}
	contact := make(map[string]any, len(fields))
	for attr, env := range fields {
		if v := os.Getenv(env); v != "" {
			contact[attr] = v
		}
	}
	return contact
}

func (s *store) available(territory string) bool {
	return !slices.Contains(s.ExcludedTerritories, territory)
}
