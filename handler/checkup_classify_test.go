package handler

import "testing"

func TestDetectFlakyPattern(t *testing.T) {
	cases := []struct {
		name   string
		path   string
		status int
		code   int
		raw    string
		want   string
	}{
		{"tx_list total>0 但 list 空", "/index/tx_list", 200, 0, `{"total":1163256675,"list":[]}`, CheckupFlakyEmptyList},
		{"validator 7011", "/index/validator/active_list", 200, 7011, `null`, CheckupFlakyBusiness7xxx},
		{"validator 7021", "/index/validator/overview", 200, 7021, `null`, CheckupFlakyBusiness7xxx},
		{"validator 7031", "/index/validator/pending_list", 200, 7031, `null`, CheckupFlakyBusiness7xxx},
		{"batch_list 2082", "/index/token/batch_list", 200, 2082, `null`, CheckupFlakyBatch2082},
		{"空 token 元数据", "/index/token_list", 200, 0, `{"total":1,"list":[{"rpc_token_metadata":{"name":"","symbol":""}}]}`, CheckupFlakyEmptyMetadata},
		{"正常 token 元数据", "/index/token_list", 200, 0, `{"total":1,"list":[{"rpc_token_metadata":{"name":"Milon","symbol":"MIL"}}]}`, ""},
		{"SFT 元数据可为空(不算抖动)", "/index/sft_list", 200, 0, `{"total":1,"list":[{"rpc_sft_metadata":{"name":"","symbol":""}}]}`, ""},
		{"大整数超 2^53", "/index/token_list", 200, 0, `{"total":1,"list":[{"total_value":18446744073709551615}]}`, CheckupFlakyBigInt},
		{"字符串里的大数字不算", "/index/token_list", 200, 0, `{"total":1,"list":[{"note":"18446744073709551615","v":123456789012345}]}`, ""},
		{"传输失败/超时", "/index/home_overview", 0, -1, ``, CheckupFlakyTimeout},
		{"HTTP 5xx", "/index/home_overview", 502, 502, `bad gateway`, CheckupFlakyHTTP5xx},
		{"total=0 的空列表正常", "/index/tx_list", 200, 0, `{"total":0,"list":[]}`, ""},
		{"非 validator 的 7011 不算", "/index/token_list", 200, 7011, `null`, ""},
	}
	for _, c := range cases {
		got := detectFlakyPattern(c.path, c.status, c.code, []byte(c.raw))
		if got != c.want {
			t.Errorf("%s: detectFlakyPattern = %q, want %q", c.name, got, c.want)
		}
	}
}

func TestHasBigIntBeyond2p53(t *testing.T) {
	cases := []struct {
		raw  string
		want bool
	}{
		{`{"a":9007199254740991}`, false},       // 2^53-1 刚好安全
		{`{"a":9007199254740992}`, true},        // 2^53 超限
		{`{"a":"18446744073709551615"}`, false}, // 引号内不算
		{`{"a":18446744073709551615}`, true},
		{`{"a":1.5,"b":1e20}`, false}, // 浮点/指数不算
		{`{"a":123,"b":[0,183840]}`, false},
		{`{"s":"esc \" 18446744073709551615","a":1}`, false},
		{`{"a":99999999999999999999999999999}`, true}, // 溢出 uint64 也超限
	}
	for _, c := range cases {
		if got := hasBigIntBeyond2p53([]byte(c.raw)); got != c.want {
			t.Errorf("hasBigIntBeyond2p53(%s) = %v, want %v", c.raw, got, c.want)
		}
	}
}

func TestCheckupScanTotalAndList(t *testing.T) {
	if total, n, ok := checkupScanTotalAndList([]byte(`{"total":12,"list":[{},{}]}`)); !ok || total != 12 || n != 2 {
		t.Errorf("got total=%d n=%d ok=%v", total, n, ok)
	}
	if _, _, ok := checkupScanTotalAndList([]byte(`{"no_total":1}`)); ok {
		t.Error("missing total should not be ok")
	}
	if _, _, ok := checkupScanTotalAndList([]byte(`not json`)); ok {
		t.Error("invalid json should not be ok")
	}
}
