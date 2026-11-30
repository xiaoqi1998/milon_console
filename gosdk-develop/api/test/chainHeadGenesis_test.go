package test

import (
	"fmt"
	"testing"

	"github.com/milon-labs/milon-go-sdk/api"
	"github.com/milon-labs/milon-go-sdk/postcard"
	"github.com/stretchr/testify/assert"
)

// 节点侧的 chain_head 在 2026-11 起多返回一个 32 字节的 genesis block hash，
// SDK 的 ChainHead 结构未同步，导致严格解码报 "32 trailing bytes"。
//
// 这里的用例锁定两条要求：
//  1. 新格式（6 字段）能解出 genesis hash，且严格模式下无尾部残留；
//  2. 旧格式（4 字段）仍能解出前 4 个字段，genesis hash 留空 —— 保证对
//     尚未升级的节点仍然兼容。

// encodeChainHeadRaw 按 wire 格式拼出 chain_head 响应体：
// chainId(varint) + blockHeight(varint) + blockHash(32B) + timestamp(varint)
// [+ genesisHash(32B)]。
func encodeChainHeadRaw(chainId, height, timestamp uint64, blockHash []byte, genesisHash []byte) []byte {
	buf := make([]byte, 0, 16+32+32)
	buf = appendUvarint(buf, chainId)
	buf = appendUvarint(buf, height)
	buf = append(buf, blockHash...)
	buf = appendUvarint(buf, timestamp)
	buf = append(buf, genesisHash...)
	return buf
}

// appendUvarint 按 postcard 的 varint 规则追加一个无符号整数。
func appendUvarint(buf []byte, v uint64) []byte {
	for {
		b := byte(v & 0x7F)
		v >>= 7
		if v != 0 {
			buf = append(buf, b|0x80)
			continue
		}
		return append(buf, b)
	}
}

func TestChainHead_GenesisHashField(t *testing.T) {
	blockHash := make([]byte, 32)
	genesisHash := make([]byte, 32)
	for i := range blockHash {
		blockHash[i] = byte(i + 1)
	}
	for i := range genesisHash {
		genesisHash[i] = byte(0xFF - i)
	}

	t.Run("new node format with genesis hash decodes in strict mode", func(t *testing.T) {
		data := encodeChainHeadRaw(10010, 7326, 1796017968000, blockHash, genesisHash)

		ch, err := postcard.DeserializePostcard(data, func(d *postcard.Deserializer) (api.ChainHead, error) {
			var out api.ChainHead
			if err := out.UnmarshalPostcard(d); err != nil {
				return out, err
			}
			return out, nil
		}, false)
		assert.NoError(t, err)
		assert.Equal(t, uint64(10010), ch.ChainId)
		assert.Equal(t, uint64(7326), ch.BlockHeight)
		assert.Equal(t, api.TxHash(blockHash), ch.BlockHash)
		assert.Equal(t, uint64(1796017968000), ch.TimestampMsecs)
		assert.Equal(t, api.TxHash(genesisHash), ch.GenesisHash)
	})

	t.Run("old node format without genesis hash still decodes", func(t *testing.T) {
		data := encodeChainHeadRaw(10010, 7326, 1796017968000, blockHash, nil)

		ch, err := postcard.DeserializePostcard(data, func(d *postcard.Deserializer) (api.ChainHead, error) {
			var out api.ChainHead
			if err := out.UnmarshalPostcard(d); err != nil {
				return out, err
			}
			return out, nil
		}, false)
		assert.NoError(t, err)
		assert.Equal(t, uint64(10010), ch.ChainId)
		assert.Equal(t, uint64(7326), ch.BlockHeight)
		assert.Equal(t, api.TxHash(blockHash), ch.BlockHash)
		assert.Equal(t, uint64(1796017968000), ch.TimestampMsecs)
		assert.Equal(t, api.TxHash{}, ch.GenesisHash)
	})

	t.Run("round trip preserves genesis hash", func(t *testing.T) {
		original := api.ChainHead{
			ChainId:        10010,
			BlockHeight:    7326,
			BlockHash:      api.TxHash(blockHash),
			TimestampMsecs: 1796017968000,
			GenesisHash:    api.TxHash(genesisHash),
		}

		data, err := postcard.SerializePostcard(&original)
		assert.NoError(t, err)

		deserialized, err := postcard.DeserializePostcard(data, func(d *postcard.Deserializer) (api.ChainHead, error) {
			var out api.ChainHead
			if err := out.UnmarshalPostcard(d); err != nil {
				return out, err
			}
			return out, nil
		}, false)
		assert.NoError(t, err)
		assert.Equal(t, original, deserialized)
	})
}

// TestChainHead_UnexpectedTrailingBytes 锁定「尾部字节数既非 0 也非 32」
// 时的行为。
//
// chain_head 的 wire 格式没有版本标记，唯一线索是尾部字节数。SDK 只在尾部
// 恰好是一个完整 hash 时消费它；其它形状原样留给 postcard 的严格/宽松
// 模式处理：
//   - 宽松模式（allowTrailing=true）仍应解出前 4 个字段——这是 postcard
//     库的既有契约，不能因新增可选字段而破坏；
//   - 严格模式（allowTrailing=false）报错，错误信息来自严格解码器。
//
// 「节点可能用了更新的 wire 格式」这句诊断由 RPC 层（decodePostcardBody）
// 补充，此处只锁定解码行为。
func TestChainHead_UnexpectedTrailingBytes(t *testing.T) {
	blockHash := make([]byte, 32)
	for i := range blockHash {
		blockHash[i] = byte(i + 1)
	}

	for _, trailing := range []int{1, 8, 16, 31, 33, 48, 64} {
		t.Run(fmt.Sprintf("trailing %d bytes", trailing), func(t *testing.T) {
			extra := make([]byte, trailing)
			for i := range extra {
				extra[i] = byte(0xAB)
			}
			data := encodeChainHeadRaw(10010, 7326, 1796017968000, blockHash, extra)

			// 宽松模式：解出前 4 个字段，尾部忽略。
			ch, err := postcard.DeserializePostcard(data, func(d *postcard.Deserializer) (api.ChainHead, error) {
				var out api.ChainHead
				if err := out.UnmarshalPostcard(d); err != nil {
					return out, err
				}
				return out, nil
			}, true)
			assert.NoError(t, err)
			assert.Equal(t, uint64(10010), ch.ChainId)
			assert.Equal(t, uint64(7326), ch.BlockHeight)

			// 严格模式：尾部未消费 → 报错。
			_, err = postcard.DeserializePostcard(data, func(d *postcard.Deserializer) (api.ChainHead, error) {
				var out api.ChainHead
				if err := out.UnmarshalPostcard(d); err != nil {
					return out, err
				}
				return out, nil
			}, false)
			assert.Error(t, err)
		})
	}
}
