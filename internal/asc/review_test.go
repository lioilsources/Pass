package asc

import (
	"crypto/md5"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestUploadReviewScreenshot(t *testing.T) {
	pemBytes, _ := testKeyPEM(t)
	png := []byte("0123456789abcdef")
	var parts [][]byte
	var commit map[string]any
	var srvURL string
	mux := http.NewServeMux()
	mux.HandleFunc("GET /v2/inAppPurchases/IAP1/appStoreReviewScreenshot", func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"data":null}`))
	})
	mux.HandleFunc("POST /v1/inAppPurchaseAppStoreReviewScreenshots", func(w http.ResponseWriter, r *http.Request) {
		var body Document
		json.NewDecoder(r.Body).Decode(&body)
		res, _ := body.One()
		if res.Attributes["fileName"] != "kaceny.png" || res.Attributes["fileSize"] != float64(len(png)) {
			t.Errorf("reservation attributes %v", res.Attributes)
		}
		w.WriteHeader(201)
		json.NewEncoder(w).Encode(map[string]any{"data": map[string]any{
			"type": reviewShotType, "id": "SHOT1",
			"attributes": map[string]any{"uploadOperations": []map[string]any{
				{"method": "PUT", "url": srvURL + "/part", "offset": 0, "length": 10, "requestHeaders": []map[string]string{{"name": "Content-Type", "value": "image/png"}}},
				{"method": "PUT", "url": srvURL + "/part", "offset": 10, "length": 6},
			}},
		}})
	})
	mux.HandleFunc("PUT /part", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "" {
			t.Error("upload part must not carry the API token")
		}
		b, _ := io.ReadAll(r.Body)
		parts = append(parts, b)
	})
	mux.HandleFunc("PATCH /v1/inAppPurchaseAppStoreReviewScreenshots/SHOT1", func(w http.ResponseWriter, r *http.Request) {
		var body Document
		json.NewDecoder(r.Body).Decode(&body)
		res, _ := body.One()
		commit = res.Attributes
		w.Write([]byte(`{"data":{"type":"inAppPurchaseAppStoreReviewScreenshots","id":"SHOT1","attributes":{"assetDeliveryState":{"state":"UPLOAD_COMPLETE"}}}}`))
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()
	srvURL = srv.URL
	c, _ := New("K", "I", pemBytes)
	c.BaseURL = srv.URL

	state, err := Live{C: c}.UploadReviewScreenshot(t.Context(), "IAP1", "store/review/kaceny.png", png)
	if err != nil {
		t.Fatal(err)
	}
	if state != "UPLOAD_COMPLETE" {
		t.Errorf("state %q", state)
	}
	if len(parts) != 2 || string(parts[0])+string(parts[1]) != string(png) {
		t.Errorf("parts %q", parts)
	}
	sum := md5.Sum(png)
	if commit["uploaded"] != true || commit["sourceFileChecksum"] != hex.EncodeToString(sum[:]) {
		t.Errorf("commit %v", commit)
	}
}

func TestUploadReviewScreenshotKeepsAcceptedOne(t *testing.T) {
	pemBytes, _ := testKeyPEM(t)
	mux := http.NewServeMux()
	mux.HandleFunc("GET /v2/inAppPurchases/IAP1/appStoreReviewScreenshot", func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"data":{"type":"inAppPurchaseAppStoreReviewScreenshots","id":"OLD","attributes":{"assetDeliveryState":{"state":"COMPLETE"}}}}`))
	})
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected %s %s", r.Method, r.URL.Path)
		w.WriteHeader(500)
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()
	c, _ := New("K", "I", pemBytes)
	c.BaseURL = srv.URL
	state, err := Live{C: c}.UploadReviewScreenshot(t.Context(), "IAP1", "x.png", []byte("png"))
	if err != nil || state != "COMPLETE" {
		t.Fatalf("state %q err %v", state, err)
	}
}
