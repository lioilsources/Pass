package asc

import (
	"bytes"
	"context"
	"crypto/md5"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"path/filepath"
	"strings"
)

// Review screenshot of a Pass product ("Review Information → Screenshot").
// Without it the product stays MISSING_METADATA and cannot go to review.
// Upload follows Apple's asset flow: reserve, PUT the parts, commit with an MD5.
// https://developer.apple.com/documentation/appstoreconnectapi/uploading-assets-to-app-store-connect

const reviewShotType = "inAppPurchaseAppStoreReviewScreenshots"

// ReviewScreenshotState returns the delivery state of the IAP's review
// screenshot ("COMPLETE", "AWAITING_UPLOAD", "FAILED", …) or "" when there is none.
func (l Live) ReviewScreenshotState(ctx context.Context, iapID string) (string, error) {
	doc, err := l.C.Get(ctx, "/v2/inAppPurchases/"+iapID+"/appStoreReviewScreenshot", nil)
	if IsNotFound(err) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	r, err := doc.One()
	if IsNotFound(err) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	return deliveryState(r), nil
}

func deliveryState(r Resource) string {
	ads, _ := r.Attributes["assetDeliveryState"].(map[string]any)
	s, _ := ads["state"].(string)
	return s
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

// UploadReviewScreenshot attaches png as the IAP's review screenshot. It never
// replaces a screenshot Apple already accepted (state COMPLETE); it returns
// that state instead, so a repeated run changes nothing.
func (l Live) UploadReviewScreenshot(ctx context.Context, iapID, name string, png []byte) (string, error) {
	state, err := l.ReviewScreenshotState(ctx, iapID)
	if err != nil {
		return "", err
	}
	if state == "COMPLETE" {
		return state, nil
	}
	doc, err := l.C.Post(ctx, "/v1/"+reviewShotType, map[string]any{"data": map[string]any{
		"type":       reviewShotType,
		"attributes": map[string]any{"fileName": filepath.Base(name), "fileSize": len(png)},
		"relationships": map[string]any{
			"inAppPurchaseV2": rel("inAppPurchases", iapID),
		},
	}})
	if err != nil {
		return "", err
	}
	res, err := doc.One()
	if err != nil {
		return "", err
	}
	var ops []uploadOperation
	raw, _ := json.Marshal(res.Attributes["uploadOperations"])
	if err := json.Unmarshal(raw, &ops); err != nil || len(ops) == 0 {
		return "", fmt.Errorf("asc: reservation %s has no upload operations", res.ID)
	}
	for _, op := range ops {
		if err := l.putPart(ctx, op, png); err != nil {
			return "", err
		}
	}
	sum := md5.Sum(png)
	doc, err = l.C.Patch(ctx, "/v1/"+reviewShotType+"/"+res.ID, map[string]any{"data": map[string]any{
		"type":       reviewShotType,
		"id":         res.ID,
		"attributes": map[string]any{"uploaded": true, "sourceFileChecksum": hex.EncodeToString(sum[:])},
	}})
	if err != nil {
		return "", err
	}
	if done, err := doc.One(); err == nil {
		if s := deliveryState(done); s != "" {
			return s, nil
		}
	}
	return "UPLOADED", nil
}

// putPart sends one slice of the file to Apple's asset storage. Those URLs
// are pre-signed: no API token goes with them.
func (l Live) putPart(ctx context.Context, op uploadOperation, data []byte) error {
	if op.Offset < 0 || op.Length < 0 || op.Offset+op.Length > len(data) {
		return fmt.Errorf("asc: upload part %d+%d outside the %d-byte file", op.Offset, op.Length, len(data))
	}
	method := op.Method
	if method == "" {
		method = http.MethodPut
	}
	req, err := http.NewRequestWithContext(ctx, method, op.URL, bytes.NewReader(data[op.Offset:op.Offset+op.Length]))
	if err != nil {
		return err
	}
	for _, h := range op.RequestHeaders {
		req.Header.Set(h.Name, h.Value)
	}
	resp, err := l.C.HTTP.Do(req)
	if err != nil {
		return fmt.Errorf("asc: upload part: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode/100 != 2 {
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 600))
		return fmt.Errorf("asc: upload part: HTTP %d %s", resp.StatusCode, strings.TrimSpace(string(b)))
	}
	return nil
}
