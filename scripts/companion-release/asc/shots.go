package main

import (
	"bytes"
	"context"
	"crypto/md5"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"image/png"
	"io/fs"
	"maps"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

const (
	deliveryWait  = 3 * time.Minute
	deliveryCheck = 3 * time.Second
)

var displayTypes = map[string]map[[2]int]string{
	"iphone": {
		{1320, 2868}: "APP_IPHONE_67",
		{1290, 2796}: "APP_IPHONE_67",
		{1260, 2736}: "APP_IPHONE_67",
		{1284, 2778}: "APP_IPHONE_65",
		{1242, 2688}: "APP_IPHONE_65",
		{1206, 2622}: "APP_IPHONE_61",
		{1179, 2556}: "APP_IPHONE_61",
		{1170, 2532}: "APP_IPHONE_61",
		{1125, 2436}: "APP_IPHONE_58",
		{1080, 2340}: "APP_IPHONE_58",
		{1242, 2208}: "APP_IPHONE_55",
		{750, 1334}:  "APP_IPHONE_47",
	},
	"ipad": {
		{2064, 2752}: "APP_IPAD_PRO_3GEN_129",
		{2048, 2732}: "APP_IPAD_PRO_3GEN_129",
		{1668, 2420}: "APP_IPAD_PRO_3GEN_11",
		{1668, 2388}: "APP_IPAD_PRO_3GEN_11",
		{1640, 2360}: "APP_IPAD_PRO_3GEN_11",
		{1488, 2266}: "APP_IPAD_PRO_3GEN_11",
		{1668, 2224}: "APP_IPAD_105",
		{1536, 2048}: "APP_IPAD_97",
	},
}

type shot struct {
	path     string
	name     string
	size     int64
	checksum string
}

type uploadOperation struct {
	Method         string `json:"method"`
	URL            string `json:"url"`
	Length         int    `json:"length"`
	Offset         int    `json:"offset"`
	RequestHeaders []struct {
		Name  string `json:"name"`
		Value string `json:"value"`
	} `json:"requestHeaders"`
}

func (p *planner) screenshots(ctx context.Context) error {
	if _, err := os.Stat(p.shotsDir); errors.Is(err, fs.ErrNotExist) {
		p.notes = append(p.notes, "screenshots: "+p.shotsDir+" does not exist, skipped")
		return nil
	}
	local, err := localShots(p.shotsDir)
	if err != nil {
		return err
	}
	sets, _, err := p.c.all(ctx, "/v1/appStoreVersionLocalizations/"+p.versionLoc.ID+"/appScreenshotSets")
	if err != nil {
		return err
	}
	for _, set := range sets {
		if _, ok := local[set.str("screenshotDisplayType")]; !ok {
			p.notes = append(p.notes, "screenshots: "+set.str("screenshotDisplayType")+" has no local files, left as is")
		}
	}
	for _, kind := range slices.Sorted(maps.Keys(local)) {
		if err := p.screenshotSet(ctx, kind, local[kind], sets); err != nil {
			return err
		}
	}
	return nil
}

func (p *planner) screenshotSet(ctx context.Context, kind string, files []shot, sets []resource) error {
	var set *resource
	for i := range sets {
		if sets[i].str("screenshotDisplayType") == kind {
			set = &sets[i]
		}
	}
	var remote []resource
	if set != nil {
		var err error
		remote, _, err = p.c.all(ctx, "/v1/appScreenshotSets/"+set.ID+"/appScreenshots")
		if err != nil {
			return err
		}
	}
	if sameShots(remote, files) {
		return nil
	}
	names := make([]string, 0, len(files))
	for _, f := range files {
		names = append(names, f.name)
	}
	line := fmt.Sprintf("replace %d screenshots with %s", len(remote), strings.Join(names, ", "))
	p.add("screenshots "+kind, []string{line}, func(ctx context.Context) error {
		setID, err := p.ensureSet(ctx, set, kind)
		if err != nil {
			return err
		}
		for _, r := range remote {
			if _, err := p.c.send(ctx, "DELETE", "/v1/appScreenshots/"+r.ID, nil); err != nil {
				return err
			}
		}
		for _, f := range files {
			if err := p.upload(ctx, setID, f); err != nil {
				return fmt.Errorf("%s: %w", f.name, err)
			}
		}
		return p.waitDelivered(ctx, setID)
	})
	return nil
}

func (p *planner) ensureSet(ctx context.Context, set *resource, kind string) (string, error) {
	if set != nil {
		return set.ID, nil
	}
	created, err := p.c.send(ctx, "POST", "/v1/appScreenshotSets", map[string]any{"data": map[string]any{
		"type":       "appScreenshotSets",
		"attributes": map[string]any{"screenshotDisplayType": kind},
		"relationships": map[string]any{
			"appStoreVersionLocalization": ref("appStoreVersionLocalizations", p.versionLoc.ID),
		},
	}})
	if err != nil {
		return "", err
	}
	return created.ID, nil
}

func (p *planner) upload(ctx context.Context, setID string, f shot) error {
	data, err := os.ReadFile(f.path)
	if err != nil {
		return err
	}
	created, err := p.c.send(ctx, "POST", "/v1/appScreenshots", map[string]any{"data": map[string]any{
		"type":          "appScreenshots",
		"attributes":    map[string]any{"fileName": f.name, "fileSize": f.size},
		"relationships": map[string]any{"appScreenshotSet": ref("appScreenshotSets", setID)},
	}})
	if err != nil {
		return err
	}
	raw, err := json.Marshal(created.Attributes["uploadOperations"])
	if err != nil {
		return err
	}
	var ops []uploadOperation
	if err := json.Unmarshal(raw, &ops); err != nil {
		return err
	}
	for _, op := range ops {
		if op.Offset < 0 || op.Length < 0 || op.Offset+op.Length > len(data) {
			return fmt.Errorf("upload operation at %d with length %d is outside the %d byte file", op.Offset, op.Length, len(data))
		}
		if err := p.c.put(ctx, op, data[op.Offset:op.Offset+op.Length]); err != nil {
			return err
		}
	}
	_, err = p.c.send(ctx, "PATCH", "/v1/appScreenshots/"+created.ID, map[string]any{"data": map[string]any{
		"type":       "appScreenshots",
		"id":         created.ID,
		"attributes": map[string]any{"uploaded": true, "sourceFileChecksum": f.checksum},
	}})
	return err
}

func (p *planner) waitDelivered(ctx context.Context, setID string) error {
	deadline := time.Now().Add(deliveryWait)
	for {
		items, _, err := p.c.all(ctx, "/v1/appScreenshotSets/"+setID+"/appScreenshots")
		if err != nil {
			return err
		}
		pending, failed := deliveryStates(items)
		if len(failed) > 0 {
			return errors.New("processing failed: " + strings.Join(failed, "; "))
		}
		if pending == 0 {
			return nil
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("%d screenshots still processing after %s", pending, deliveryWait)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(deliveryCheck):
		}
	}
}

func (c *client) put(ctx context.Context, op uploadOperation, part []byte) error {
	req, err := http.NewRequestWithContext(ctx, op.Method, op.URL, bytes.NewReader(part))
	if err != nil {
		return err
	}
	for _, h := range op.RequestHeaders {
		req.Header.Set(h.Name, h.Value)
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		return fmt.Errorf("upload part at %d: %s", op.Offset, resp.Status)
	}
	return nil
}

func localShots(dir string) (map[string][]shot, error) {
	out := make(map[string][]shot)
	for _, family := range slices.Sorted(maps.Keys(displayTypes)) {
		paths, err := filepath.Glob(filepath.Join(dir, family, "*.png"))
		if err != nil {
			return nil, err
		}
		slices.Sort(paths)
		for _, path := range paths {
			kind, f, err := readShot(family, path)
			if err != nil {
				return nil, err
			}
			out[kind] = append(out[kind], f)
		}
	}
	return out, nil
}

func readShot(family, path string) (string, shot, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return "", shot{}, err
	}
	cfg, err := png.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return "", shot{}, fmt.Errorf("%s: %w", path, err)
	}
	kind, ok := displayType(family, cfg.Width, cfg.Height)
	if !ok {
		return "", shot{}, fmt.Errorf("%s: %dx%d is no App Store %s screenshot size", path, cfg.Width, cfg.Height, family)
	}
	sum := md5.Sum(data)
	return kind, shot{
		path:     path,
		name:     filepath.Base(path),
		size:     int64(len(data)),
		checksum: hex.EncodeToString(sum[:]),
	}, nil
}

func displayType(family string, width, height int) (string, bool) {
	kind, ok := displayTypes[family][[2]int{min(width, height), max(width, height)}]
	return kind, ok
}

func sameShots(remote []resource, files []shot) bool {
	if len(remote) != len(files) {
		return false
	}
	for i, r := range remote {
		if r.str("fileName") != files[i].name || r.str("sourceFileChecksum") != files[i].checksum {
			return false
		}
	}
	return true
}

func deliveryStates(items []resource) (int, []string) {
	pending := 0
	var failed []string
	for _, item := range items {
		state, _ := item.Attributes["assetDeliveryState"].(map[string]any)
		switch state["state"] {
		case "COMPLETE":
		case "FAILED":
			failed = append(failed, fmt.Sprintf("%s: %v", item.str("fileName"), state["errors"]))
		default:
			pending++
		}
	}
	return pending, failed
}
