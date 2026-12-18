package test

import (
	"github.com/milon-labs/milon-go-sdk/api"
	"testing"

	"github.com/milon-labs/milon-go-sdk/postcard"
	"github.com/stretchr/testify/assert"
)

func TestChainHead_MarshalPostcard(t *testing.T) {
	t.Run("round trip with all fields populated", func(t *testing.T) {
		original := api.ChainHead{
			ChainId:        900000001,
			BlockHeight:    1234567890,
			BlockHash:      api.TxHash{1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15, 16, 17, 18, 19, 20, 21, 22, 23, 24, 25, 26, 27, 28, 29, 30, 31, 32},
			TimestampMsecs: 9876543210,
			GenesisHash:    api.TxHash{32, 31, 30, 29, 28, 27, 26, 25, 24, 23, 22, 21, 20, 19, 18, 17, 16, 15, 14, 13, 12, 11, 10, 9, 8, 7, 6, 5, 4, 3, 2, 1},
		}

		data, err := postcard.SerializePostcard(&original)
		assert.NoError(t, err)

		deserialized, err := postcard.DeserializePostcard(data, func(d *postcard.Deserializer) (api.ChainHead, error) {
			var ch api.ChainHead
			if err = ch.UnmarshalPostcard(d); err != nil {
				return ch, err
			}
			return ch, nil
		}, false)
		assert.NoError(t, err)
		assert.Equal(t, original.ChainId, deserialized.ChainId)
		assert.Equal(t, original.BlockHeight, deserialized.BlockHeight)
		assert.Equal(t, original.BlockHash, deserialized.BlockHash)
		assert.Equal(t, original.TimestampMsecs, deserialized.TimestampMsecs)
		assert.Equal(t, original.GenesisHash, deserialized.GenesisHash)
	})

	t.Run("round trip with zero values", func(t *testing.T) {
		original := api.ChainHead{
			ChainId:        0,
			BlockHeight:    0,
			BlockHash:      api.TxHash{},
			TimestampMsecs: 0,
		}

		data, err := postcard.SerializePostcard(&original)
		assert.NoError(t, err)

		deserialized, err := postcard.DeserializePostcard(data, func(d *postcard.Deserializer) (api.ChainHead, error) {
			var ch api.ChainHead
			if err = ch.UnmarshalPostcard(d); err != nil {
				return ch, err
			}
			return ch, nil
		}, false)
		assert.NoError(t, err)
		assert.Equal(t, original.ChainId, deserialized.ChainId)
		assert.Equal(t, original.BlockHeight, deserialized.BlockHeight)
		assert.Equal(t, original.BlockHash, deserialized.BlockHash)
		assert.Equal(t, original.TimestampMsecs, deserialized.TimestampMsecs)
	})

	t.Run("round trip with max uint64 values", func(t *testing.T) {
		original := api.ChainHead{
			ChainId:        18446744073709551615,
			BlockHeight:    18446744073709551615,
			BlockHash:      api.TxHash{0xFF, 0xFF, 0xFF, 0xFF, 0xFF, 0xFF, 0xFF, 0xFF, 0xFF, 0xFF, 0xFF, 0xFF, 0xFF, 0xFF, 0xFF, 0xFF, 0xFF, 0xFF, 0xFF, 0xFF, 0xFF, 0xFF, 0xFF, 0xFF, 0xFF, 0xFF, 0xFF, 0xFF, 0xFF, 0xFF, 0xFF, 0xFF},
			TimestampMsecs: 18446744073709551615,
		}

		data, err := postcard.SerializePostcard(&original)
		assert.NoError(t, err)

		deserialized, err := postcard.DeserializePostcard(data, func(d *postcard.Deserializer) (api.ChainHead, error) {
			var ch api.ChainHead
			if err = ch.UnmarshalPostcard(d); err != nil {
				return ch, err
			}
			return ch, nil
		}, false)
		assert.NoError(t, err)
		assert.Equal(t, original.ChainId, deserialized.ChainId)
		assert.Equal(t, original.BlockHeight, deserialized.BlockHeight)
		assert.Equal(t, original.BlockHash, deserialized.BlockHash)
		assert.Equal(t, original.TimestampMsecs, deserialized.TimestampMsecs)
	})

	t.Run("serialized data is deterministic", func(t *testing.T) {
		ch1 := api.ChainHead{
			ChainId:        100,
			BlockHeight:    200,
			BlockHash:      api.TxHash{0xAA, 0xBB, 0xCC},
			TimestampMsecs: 300,
		}

		ch2 := api.ChainHead{
			ChainId:        100,
			BlockHeight:    200,
			BlockHash:      api.TxHash{0xAA, 0xBB, 0xCC},
			TimestampMsecs: 300,
		}

		data1, err := postcard.SerializePostcard(&ch1)
		assert.NoError(t, err)

		data2, err := postcard.SerializePostcard(&ch2)
		assert.NoError(t, err)

		assert.Equal(t, data1, data2)
	})
}

func TestChainHead_DeserializeErrors(t *testing.T) {
	t.Run("empty data", func(t *testing.T) {
		_, err := postcard.DeserializePostcard([]byte{}, func(d *postcard.Deserializer) (api.ChainHead, error) {
			var ch api.ChainHead
			if err := ch.UnmarshalPostcard(d); err != nil {
				return ch, err
			}
			return ch, nil
		}, false)
		assert.Error(t, err)
	})

	t.Run("truncated data - only chain id", func(t *testing.T) {
		_, err := postcard.DeserializePostcard([]byte{0x01}, func(d *postcard.Deserializer) (api.ChainHead, error) {
			var ch api.ChainHead
			if err := ch.UnmarshalPostcard(d); err != nil {
				return ch, err
			}
			return ch, nil
		}, false)
		assert.Error(t, err)

	})

	t.Run("truncated data - missing block hash", func(t *testing.T) {
		_, err := postcard.DeserializePostcard([]byte{0x01, 0x01}, func(d *postcard.Deserializer) (api.ChainHead, error) {
			var ch api.ChainHead
			if err := ch.UnmarshalPostcard(d); err != nil {
				return ch, err
			}
			return ch, nil
		}, false)
		assert.Error(t, err)
	})

	t.Run("trailing bytes not allowed", func(t *testing.T) {
		original := api.ChainHead{
			ChainId:        1,
			BlockHeight:    2,
			BlockHash:      api.TxHash{3, 4, 5},
			TimestampMsecs: 6,
		}

		data, err := postcard.SerializePostcard(&original)
		assert.NoError(t, err)

		dataWithTrailing := append(data, 0xFF, 0xFF)

		_, err = postcard.DeserializePostcard(dataWithTrailing, func(d *postcard.Deserializer) (api.ChainHead, error) {
			var ch api.ChainHead
			if err = ch.UnmarshalPostcard(d); err != nil {
				return ch, err
			}
			return ch, nil
		}, false)
		assert.Error(t, err)
	})

	t.Run("trailing bytes allowed", func(t *testing.T) {
		original := api.ChainHead{
			ChainId:        1,
			BlockHeight:    2,
			BlockHash:      api.TxHash{3, 4, 5},
			TimestampMsecs: 6,
		}

		data, err := postcard.SerializePostcard(&original)
		assert.NoError(t, err)

		dataWithTrailing := append(data, 0xFF, 0xFF)

		_, err = postcard.DeserializePostcard(dataWithTrailing, func(d *postcard.Deserializer) (api.ChainHead, error) {
			var ch api.ChainHead
			if err = ch.UnmarshalPostcard(d); err != nil {
				return ch, err
			}
			return ch, nil
		}, true)
		assert.NoError(t, err)
	})

	// 老节点（2026-11 之前）不返回创世哈希，chain_head 的响应体到
	// TimestampMsecs 为止。解码必须成功，且 GenesisHash 保持零值——链重置
	// 检测依赖这个字段，"读不到"不能变成"解码失败"。
	t.Run("legacy node without genesis hash", func(t *testing.T) {
		s := postcard.NewSerializer()
		assert.NoError(t, s.SerializeU64(10010))
		assert.NoError(t, s.SerializeU64(1652))
		blockHash := api.TxHash{0xAB, 0xCD}
		s.SerializeFixedBytes(blockHash[:])
		assert.NoError(t, s.SerializeU64(1797564239500))

		legacyBody := s.Bytes()

		ch, err := postcard.DeserializePostcard(legacyBody, func(d *postcard.Deserializer) (api.ChainHead, error) {
			var head api.ChainHead
			if err := head.UnmarshalPostcard(d); err != nil {
				return head, err
			}
			return head, nil
		}, false)
		assert.NoError(t, err)
		assert.Equal(t, uint64(10010), ch.ChainId)
		assert.Equal(t, uint64(1652), ch.BlockHeight)
		assert.Equal(t, uint64(1797564239500), ch.TimestampMsecs)
		assert.Equal(t, api.TxHash{}, ch.GenesisHash)
	})
}
