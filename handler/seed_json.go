package handler

import (
	"bytes"
	"encoding/json"
)

// ==================== 播种器:JSON 序列化 ====================
// 标准库 json.Marshal 默认做 HTML 转义(& → \u0026、< → \u003c、> → \u003e),
// 会污染落盘的测试数据(如 attribute "scenario=transferable&multi-holder=true")。
// 播种器统一走这里的无转义序列化;注意 SeedConfigHash 等哈希指纹仍用原生
// json.Marshal(输出只进 sha256,保持哈希稳定,不可切换)。

// seedMarshalIndent 等价 json.MarshalIndent(v, "", " "),但关闭 HTML 转义。
// 输出末尾带换行(Encoder.Encode 语义),落盘文件多一个换行无害。
func seedMarshalIndent(v any) ([]byte, error) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", " ")
	if err := enc.Encode(v); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}
