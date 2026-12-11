package helper

import (
	"fmt"
	"github.com/milon-labs/milon-go-sdk/api"
)

// CheckTxSuccess returns an error when the on-chain receipt is not successful,
// reporting the on-chain error code when available.
//
// Any state other than api.TxStateSuccess is treated as failure, including
// api.TxStateFailed (2) and api.TxStatePreFail (3, added by f4fc8649 for
// pre-execution rejections such as signature/gas conflicts detected before
// the transaction body runs).
func CheckTxSuccess(txHistory *api.TxHistory) error {
	if txHistory == nil {
		return fmt.Errorf("transaction history is nil")
	}
	if txHistory.Receipt.State != api.TxStateSuccess {
		code := uint16(0)
		if txHistory.Receipt.Error != nil {
			code = *txHistory.Receipt.Error
		}
		switch txHistory.Receipt.State {
		case api.TxStatePreFail:
			return fmt.Errorf("transaction pre-failed on chain: error code = %d", code)
		case api.TxStatePending:
			return fmt.Errorf("transaction still pending on chain: error code = %d", code)
		default:
			return fmt.Errorf("transaction failed on chain: error code = %d", code)
		}
	}
	return nil
}
