package wallet

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestInit(t *testing.T) {
	Init("https://example.com/api", "test_key")
	c := GetClient()
	if c == nil {
		t.Fatal("GetClient() returned nil after Init")
	}
	if c.BaseURL != "https://example.com/api" {
		t.Errorf("BaseURL = %q, want %q", c.BaseURL, "https://example.com/api")
	}
	if c.Key != "test_key" {
		t.Errorf("Key = %q, want %q", c.Key, "test_key")
	}
}

func TestInitTrimsTrailingSlash(t *testing.T) {
	Init("https://example.com/api/", "key")
	c := GetClient()
	if c.BaseURL != "https://example.com/api" {
		t.Errorf("BaseURL = %q, want trailing slash trimmed", c.BaseURL)
	}
}

func decodeJSONBody(t *testing.T, r *http.Request) map[string]any {
	t.Helper()
	if ct := r.Header.Get("Content-Type"); ct != "application/json" {
		t.Errorf("Content-Type = %q, want application/json", ct)
	}
	var body map[string]any
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		t.Fatalf("decode json body: %v", err)
	}
	return body
}

func TestRegisterThirdParty(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/order/register_thirdparty" {
			t.Errorf("unexpected path: %s", r.URL.Path)
		}
		body := decodeJSONBody(t, r)
		if body["phone"] != "13800138000" {
			t.Errorf("phone = %v, want %q", body["phone"], "13800138000")
		}
		if r.Header.Get("X-Thirdparty-Key") != "mh13813M" {
			t.Errorf("X-Thirdparty-Key = %q, want %q", r.Header.Get("X-Thirdparty-Key"), "mh13813M")
		}
		if _, ok := body["key"]; ok {
			t.Errorf("body key = %v, want absent", body["key"])
		}
		if body["third_uid"] != "9527" {
			t.Errorf("third_uid = %v, want %q", body["third_uid"], "9527")
		}

		data := RegisterData{UserID: 12345, UUID: "test-uuid", Phone: "13800138000"}
		raw, _ := json.Marshal(data)
		resp := apiResponse{Code: 1, Msg: "注册成功", Data: raw}
		json.NewEncoder(w).Encode(resp)
	}))
	defer server.Close()

	c := &Client{
		BaseURL:    server.URL,
		Key:        "mh13813M",
		HTTPClient: server.Client(),
	}

	result, err := c.RegisterThirdParty("13800138000", "abc123456", "9527")
	if err != nil {
		t.Fatalf("RegisterThirdParty() error = %v", err)
	}
	uid, err := ParseRegisterUserID(result.UserID)
	if err != nil || uid != 12345 {
		t.Errorf("UserID = %v (%v), want 12345", result.UserID, err)
	}
	if result.UUID != "test-uuid" {
		t.Errorf("UUID = %q, want %q", result.UUID, "test-uuid")
	}
}

func TestSendFunds(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/order/sendfunds_thirdparty" {
			t.Errorf("unexpected path: %s", r.URL.Path)
		}
		body := decodeJSONBody(t, r)
		if body["senduid"] != float64(12345) {
			t.Errorf("senduid = %v, want 12345", body["senduid"])
		}
		if body["recvuid"] != float64(23456) {
			t.Errorf("recvuid = %v, want 23456", body["recvuid"])
		}
		if body["Amount"] != 25.5 {
			t.Errorf("Amount = %v, want 25.5", body["Amount"])
		}
		if body["remark"] != "reward" {
			t.Errorf("remark = %v, want %q", body["remark"], "reward")
		}

		data := TransferData{SendUID: 12345, RecvUID: 23456, Amount: 25.5, Currency: "USDT"}
		raw, _ := json.Marshal(data)
		resp := apiResponse{Code: 1, Msg: "转账成功", Data: raw}
		json.NewEncoder(w).Encode(resp)
	}))
	defer server.Close()

	c := &Client{
		BaseURL:    server.URL,
		Key:        "mh13813M",
		HTTPClient: server.Client(),
	}

	result, err := c.SendFunds(12345, 23456, 25.5, "reward")
	if err != nil {
		t.Fatalf("SendFunds() error = %v", err)
	}
	if result.Amount != 25.5 {
		t.Errorf("Amount = %v, want 25.5", result.Amount)
	}
	if result.Currency != "USDT" {
		t.Errorf("Currency = %q, want %q", result.Currency, "USDT")
	}
}

func TestGetUserFunds(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/order/getuserfunds_thirdparty" {
			t.Errorf("unexpected path: %s", r.URL.Path)
		}
		if r.Header.Get("X-Thirdparty-Key") != "mh13813M" {
			t.Errorf("X-Thirdparty-Key = %q, want %q", r.Header.Get("X-Thirdparty-Key"), "mh13813M")
		}
		body := decodeJSONBody(t, r)
		if body["key"] != "abc123456" {
			t.Errorf("key = %v, want user password", body["key"])
		}
		if body["fundstype"] != "tronusdt" {
			t.Errorf("fundstype = %v, want %q", body["fundstype"], "tronusdt")
		}

		data := BalanceData{UID: 12345, FundsType: "tronusdt", CurrencyID: 1, Balance: 100.5}
		raw, _ := json.Marshal(data)
		resp := apiResponse{Code: 1, Msg: "success", Data: raw}
		json.NewEncoder(w).Encode(resp)
	}))
	defer server.Close()

	c := &Client{
		BaseURL:    server.URL,
		Key:        "mh13813M",
		HTTPClient: server.Client(),
	}

	result, err := c.GetUserFunds(12345, "tronusdt", "abc123456")
	if err != nil {
		t.Fatalf("GetUserFunds() error = %v", err)
	}
	if result.Balance != 100.5 {
		t.Errorf("Balance = %v, want 100.5", result.Balance)
	}
}

func TestGetBillList(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/bill/thirdBillListall" {
			t.Errorf("unexpected path: %s", r.URL.Path)
		}

		data := BillListData{
			Data: []*BillItem{
				{ID: 32370, UID: 12345, CurrencyID: 1, Account: 11, BillType: "站内转账-转出", CurrencyName: "USDT"},
			},
			Page:     "0",
			PageSize: "20",
			Count:    1,
		}
		raw, _ := json.Marshal(data)
		resp := apiResponse{Code: 1, Msg: "success", Data: raw}
		json.NewEncoder(w).Encode(resp)
	}))
	defer server.Close()

	c := &Client{
		BaseURL:    server.URL,
		Key:        "mh13813M",
		HTTPClient: server.Client(),
	}

	result, err := c.GetBillList(12345, 0, 20)
	if err != nil {
		t.Fatalf("GetBillList() error = %v", err)
	}
	if result.Count != 1 {
		t.Errorf("Count = %d, want 1", result.Count)
	}
	if len(result.Data) != 1 {
		t.Fatalf("Data length = %d, want 1", len(result.Data))
	}
	if result.Data[0].CurrencyName != "USDT" {
		t.Errorf("CurrencyName = %q, want %q", result.Data[0].CurrencyName, "USDT")
	}
}

func TestGetPayInfo(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		data := PayInfoData{
			Address:     "TGXtDYHZdtXFXUAz1GRTtvhSZiRQM8UmUV",
			Chain:       "tron",
			Symbol:      "USDT-TRC",
			TimeLeftSec: 10800,
		}
		raw, _ := json.Marshal(data)
		resp := apiResponse{Code: 1, Msg: "ok", Data: raw}
		json.NewEncoder(w).Encode(resp)
	}))
	defer server.Close()

	c := &Client{
		BaseURL:    server.URL,
		Key:        "mh13813M",
		HTTPClient: server.Client(),
	}

	result, err := c.GetPayInfo(12345)
	if err != nil {
		t.Fatalf("GetPayInfo() error = %v", err)
	}
	if result.Address != "TGXtDYHZdtXFXUAz1GRTtvhSZiRQM8UmUV" {
		t.Errorf("Address = %q, want expected address", result.Address)
	}
	if result.Chain != "tron" {
		t.Errorf("Chain = %q, want %q", result.Chain, "tron")
	}
}

func TestAPIError(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		resp := apiResponse{Code: 0, Msg: "密钥验证失败"}
		json.NewEncoder(w).Encode(resp)
	}))
	defer server.Close()

	c := &Client{
		BaseURL:    server.URL,
		Key:        "wrong_key",
		HTTPClient: server.Client(),
	}

	_, err := c.RegisterThirdParty("test", "test", "test")
	if err == nil {
		t.Fatal("expected error for code=0 response")
	}
}

func TestFreezeAccount(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/order/freezeAccount" {
			t.Errorf("unexpected path: %s", r.URL.Path)
		}

		raw, _ := json.Marshal(FreezeAccountData{BillID: 1001})
		json.NewEncoder(w).Encode(apiResponse{Code: 1, Msg: "success", Data: raw})
	}))
	defer server.Close()

	c := &Client{
		BaseURL:    server.URL,
		Key:        "mh13813M",
		HTTPClient: server.Client(),
	}

	billID, err := c.FreezeAccount("9527", 12345, 50, 1)
	if err != nil {
		t.Fatalf("FreezeAccount() error = %v", err)
	}
	if billID != 1001 {
		t.Fatalf("FreezeAccount() billID = %d, want 1001", billID)
	}
}

func TestFreezeAccountBillIDString(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"code":1,"msg":"success","data":{"bill_id":"78"}}`))
	}))
	defer server.Close()

	c := &Client{BaseURL: server.URL, Key: "k", HTTPClient: server.Client()}
	billID, err := c.FreezeAccount("9527", 12345, 50, 1)
	if err != nil {
		t.Fatalf("FreezeAccount() error = %v", err)
	}
	if billID != 78 {
		t.Fatalf("FreezeAccount() billID = %d, want 78", billID)
	}
}

func TestGetAccountAssets(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		data := map[string]*AccountAsset{
			"1": {ID: 1, Name: "USDT", Digit: 6, Account: "100.500000"},
		}
		raw, _ := json.Marshal(data)
		resp := apiResponse{Code: 1, Msg: "success", Data: raw}
		json.NewEncoder(w).Encode(resp)
	}))
	defer server.Close()

	c := &Client{
		BaseURL:    server.URL,
		Key:        "mh13813M",
		HTTPClient: server.Client(),
	}

	result, err := c.GetAccountAssets("9527", 12345)
	if err != nil {
		t.Fatalf("GetAccountAssets() error = %v", err)
	}
	asset, ok := result["1"]
	if !ok {
		t.Fatal("expected key '1' in assets")
	}
	if asset.Name != "USDT" {
		t.Errorf("Name = %q, want %q", asset.Name, "USDT")
	}
}
