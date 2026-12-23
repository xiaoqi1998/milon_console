package milon

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/binary"
	"errors"
	"fmt"
	"net"
	"time"

	"github.com/btcsuite/btcutil/base58"
	"github.com/milon-labs/milon-go-sdk/crypto"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials"
	"google.golang.org/grpc/credentials/insecure"
	_ "google.golang.org/grpc/encoding/gzip"
	"google.golang.org/grpc/keepalive"
	"google.golang.org/grpc/metadata"
)

// Passthrough codec: bypasses protobuf and sends/receives raw Postcard bytes directly
type rawFrame struct{ payload []byte }
type rawCodec struct{}

func (rawCodec) Marshal(v any) ([]byte, error)   { return v.(*rawFrame).payload, nil }
func (rawCodec) Unmarshal(d []byte, v any) error { v.(*rawFrame).payload = d; return nil }
func (rawCodec) Name() string                    { return "postcard" }

// Stream frame kinds received (v2 protocol: ServerCommand has only three variants: Block/CaughtUp/Pong)
const (
	FrameKindBlock    uint64 = 0 // Block
	FrameKindCaughtUp uint64 = 1 // CaughtUp
	FrameKindPong     uint64 = 2 // Pong
)

// ErrTxDecode marks "a transaction within a block frame failed postcard decoding", distinguishing it from network/transport errors.
// A decode failure almost always means the client decoder is out of sync with the on-chain protocol (e.g. a field missed during a protocol upgrade); it is a systemic anomaly rather than a transient fault.
// Consumers can check errors.Is(err, ErrTxDecode) and then decide for themselves whether to halt and alert or reconnect and retry,
// instead of blindly reconnecting as if it were an ordinary network error. The error returned by Next/StreamBlocks wraps this sentinel.
var ErrTxDecode = errors.New("milon: tx history decode failed")

func putVarint(b []byte, v uint64) []byte {
	for v >= 0x80 {
		b = append(b, byte(v)|0x80)
		v >>= 7
	}
	return append(b, byte(v))
}

// encodeSubscribe Subscribe(v2): variant 0, field order consumer_id / start_height / max_in_flight
func encodeSubscribe(consumerID string, startHeight uint64, maxInFlight uint32) []byte {
	b := putVarint(nil, 0)                    // variant index, written only once
	b = putVarint(b, uint64(len(consumerID))) // ① consumerID
	b = append(b, consumerID...)
	b = putVarint(b, startHeight)            // ② startHeight
	return putVarint(b, uint64(maxInFlight)) // ③ maxInFlight
}

// encodeAck Ack: variant 1
func encodeAck(height uint64) []byte {
	return putVarint([]byte{1}, height)
}

// StreamFrame is a frame received from the stream
type StreamFrame struct {
	Kind           uint64
	BlockHeight    uint64 // valid when Kind=FrameKindBlock
	GenesisHash    string // base58 of genesis_hash[32]; only v3+ envelopes fill it, empty for older envelopes
	Histories      []*FramedHistory
	BlockRawLen    int
	CaughtUpHeight uint64 // valid when Kind=FrameKindCaughtUp
}

// BlockStream is a connection to the chain node's gRPC bidirectional stream (low-level control interface; can be used with your own ctx)
type BlockStream struct {
	conn   *grpc.ClientConn
	stream grpc.ClientStream
}

// streamMaxRecvMsgSize is the per-frame receive limit: gRPC defaults to 4MB and exceeding it reports ResourceExhausted;
// after the stream breaks and reconnects the server resends the same block and fails again, getting stuck on that block forever; raise it to 32MB to accommodate oversized blocks.
const streamMaxRecvMsgSize = 64 << 20

// tlsPort is the port treated as TLS: public gRPC endpoints are published on 443
const tlsPort = "443"

// streamPath is the v2 stream service path (milon_grpc_core::STREAM_PATH_V2); the node also keeps the legacy v1 route.
const streamPath = "/milon.grpc.v2.Stream/Bidi"

// blockEnvelopeChecksumDomain is the domain of block_envelope_checksum, matching milon_crypto's BLOCK_ENVELOPE_DOMAIN.
const blockEnvelopeChecksumDomain = "grpc-block-envelope-v2"

// NewBlockStream connects to the node's gRPC bidirectional stream
//
// The transport is picked by port: 443 is assumed to be TLS. Public nodes sit behind
// Cloudflare, where a plaintext h2c preface is answered with a literal HTTP/1.1 400
// (grpc-go then reports frame too large, the frame header looked like an HTTP/1.1 header);
// every other port keeps the plaintext h2c path of self-hosted nodes.
func NewBlockStream(ctx context.Context, addr string) (*BlockStream, error) {
	creds := insecure.NewCredentials()
	if host, port, err := net.SplitHostPort(addr); err == nil && port == tlsPort {
		creds = credentials.NewTLS(&tls.Config{ServerName: host, MinVersion: tls.VersionTLS12})
	}

	conn, err := grpc.NewClient(addr,
		grpc.WithTransportCredentials(creds),
		grpc.WithKeepaliveParams(keepalive.ClientParameters{
			Time:                20 * time.Second,
			Timeout:             10 * time.Second,
			PermitWithoutStream: true,
		}),
		grpc.WithDefaultCallOptions(grpc.ForceCodec(rawCodec{}), grpc.MaxCallRecvMsgSize(streamMaxRecvMsgSize)),
	)
	if err != nil {
		return nil, err
	}

	streamCtx := metadata.AppendToOutgoingContext(ctx,
		"x-milon-codec", "postcard",
		"x-milon-protocol-version", "2",
	)
	stream, err := conn.NewStream(streamCtx, &grpc.StreamDesc{
		StreamName:    "Bidi",
		ServerStreams: true,
		ClientStreams: true,
	}, streamPath)
	if err != nil {
		conn.Close()
		return nil, err
	}

	return &BlockStream{conn: conn, stream: stream}, nil
}

// Subscribe sends a block subscription request (v2 no longer has the includeTx parameter)
func (s *BlockStream) Subscribe(consumerID string, startHeight uint64, maxInFlight uint32) error {
	return s.stream.SendMsg(&rawFrame{payload: encodeSubscribe(consumerID, startHeight, maxInFlight)})
}

// Ack acknowledges block consumption
func (s *BlockStream) Ack(height uint64) error {
	return s.stream.SendMsg(&rawFrame{payload: encodeAck(height)})
}

// Next receives and parses the next frame
func (s *BlockStream) Next() (*StreamFrame, error) {
	var frame rawFrame
	if err := s.stream.RecvMsg(&frame); err != nil {
		return nil, err
	}
	return decodeStreamFrame(frame.payload)
}

// Close closes the underlying connection
func (s *BlockStream) Close() error {
	return s.conn.Close()
}

func decodeStreamFrame(payload []byte) (*StreamFrame, error) {
	r := newPcReader(payload)

	kind, err := r.varint()
	if err != nil {
		return nil, fmt.Errorf("read frame kind failed: %w", err)
	}

	frame := &StreamFrame{Kind: kind}
	switch kind {
	case FrameKindBlock:
		var envelopeVersion uint64
		//V3 BlockEnvelopeHeader(block_envelope.rs): u16/u64/u32 are all varint, hash is fixed-length;
		//field order: envelopeVersion/chainID/(genesisHash, v3+)/height/epoch/slot/blockHash/parentHash/stateHash/(membershipHash, v2+)/txRoot/txCount/timestampMsecs/schemaSetID/payloadChecksum
		if envelopeVersion, err = r.varint(); err != nil { //envelopeVersion
			return nil, err
		}
		if _, err = r.varint(); err != nil { //chainID
			return nil, err
		}
		if envelopeVersion >= 3 {
			//v3 inserts genesisHash[32] right after chainID (hash of block zero from the committed chain metadata).
			//Skipping it shifts every following field by 32 bytes: height/epoch/slot are read out of hash bytes and the frame dies with unexpected EOF (or a corrupted tx history slice at tx[0]).
			var genesisHash []byte
			if genesisHash, err = r.fixed(32); err != nil { //genesisHash
				return nil, err
			}
			frame.GenesisHash = base58.Encode(genesisHash) //the same chain always carries the same genesis hash; consumers may record it once
		}
		if frame.BlockHeight, err = r.varint(); err != nil { //height
			return nil, err
		}
		if _, err = r.varint(); err != nil { //epoch
			return nil, err
		}
		if _, err = r.varint(); err != nil { //slot (newly added field, envelope_version unchanged; failing to read it would misalign all subsequent fields)
			return nil, err
		}
		if _, err = r.fixed(32); err != nil { //blockHash
			return nil, err
		}
		if _, err = r.fixed(32); err != nil { //parentHash
			return nil, err
		}
		if _, err = r.fixed(32); err != nil { //stateHash
			return nil, err
		}
		if envelopeVersion >= 2 {
			//v2 inserts membershipHash[32] right after stateHash (frozen next-epoch inputs, all zero for ordinary blocks).
			//Skipping it shifts every following field by 32 bytes: block_raw length is read as an absurd number and the frame dies with unexpected EOF.
			if _, err = r.fixed(32); err != nil { //membershipHash
				return nil, err
			}
		}
		if _, err = r.fixed(32); err != nil { //txRoot
			return nil, err
		}
		if _, err = r.varint(); err != nil { //txCount u32
			return nil, err
		}
		if _, err = r.varint(); err != nil { //timestampMsecs
			return nil, err
		}
		if _, err = r.varint(); err != nil { //schemaSetID
			return nil, err
		}
		payloadChecksum, err := r.fixed(32) //payloadChecksum
		if err != nil {
			return nil, err
		}

		blockRaw, err := r.bytesVar()
		if err != nil {
			return nil, err
		}
		frame.BlockRawLen = len(blockRaw)

		// block_envelope_checksum: domain-separated BLAKE3 over length-delimited block_raw followed by every raw tx history
		hasher := crypto.AcquireHasher([]byte(blockEnvelopeChecksumDomain))
		defer crypto.ReleaseHasher(hasher)
		writePart := func(part []byte) {
			hasher.Write(binary.BigEndian.AppendUint64(nil, uint64(len(part))))
			hasher.Write(part)
		}
		writePart(blockRaw)

		txCount, err := r.varint()
		if err != nil {
			return nil, err
		}
		frame.Histories = make([]*FramedHistory, 0, txCount)
		for i := 0; i < int(txCount); i++ {
			txHistory, err := r.bytesVar() //postcard bytes of FramedHistory
			if err != nil {
				return nil, err
			}
			writePart(txHistory)
			fh, err := decodeFramedHistory(txHistory)
			if err != nil {
				// A single decode failure = the decoder is out of sync with the on-chain protocol (e.g. a protocol upgrade changed the postcard fields); it is a systemic anomaly:
				// silently skipping is not allowed—the block would still advance and all resource changes of that transaction (balances/holders/accounts/SFT) would be lost without a trace.
				// Wrap it with the ErrTxDecode sentinel so consumers can check errors.Is and halt with an alert; un-Acked blocks can be rescanned after reconnection.
				return nil, fmt.Errorf("%w: tx[%d] at block %d: %v", ErrTxDecode, i, frame.BlockHeight, err)
			}
			frame.Histories = append(frame.Histories, fh)
		}

		var computed [32]byte
		hasher.Sum(computed[:0])
		if !bytes.Equal(computed[:], payloadChecksum) {
			return nil, fmt.Errorf("block %d payload checksum mismatch: header %x computed %x", frame.BlockHeight, payloadChecksum, computed)
		}
	case FrameKindCaughtUp:
		frame.CaughtUpHeight, err = r.varint()
		if err != nil {
			return nil, err
		}
	case FrameKindPong:
	}

	return frame, nil
}

// ========================================
// Client.StreamBlocks — high-level block stream entry point
// ========================================

// streamMaxInFlight is the default subscription parameter max_in_flight for StreamBlocks: the in-flight limit of un-Acked blocks
const streamMaxInFlight = 64

// StreamBlocks subscribes to the chain node's block stream starting from startBlock, invoking onBlockDone for each block.
//
// Two parameters:
//  1. startBlock  —— the starting block height of the subscription (e.g. 0 means starting from the genesis block);
//  2. onBlockDone —— called when all transactions of the current block have been fetched, receiving the block height and the decoded transaction list;
//     return true to continue fetching the next block (the SDK automatically Acks the current block), or false to stop fetching and return nil normally.
func (client *Client) StreamBlocks(startBlock uint64, onBlockDone func(blockHeight uint64, histories []*FramedHistory) bool) error {
	if client.network.GrpcAddr == "" {
		return fmt.Errorf("network %q has no grpc address configured", client.network.Name)
	}

	stream, err := NewBlockStream(context.Background(), client.network.GrpcAddr)
	if err != nil {
		return err
	}
	defer stream.Close()

	// consumer_id must be unique (a duplicate ID is rejected when the server enables uniqueness validation); use an in-process nanosecond timestamp to ensure uniqueness;
	// the character set is limited to [a-zA-Z0-9._-:] and the length to 1..=128
	consumerID := fmt.Sprintf("milon-go-sdk-%d", time.Now().UnixNano())
	if err = stream.Subscribe(consumerID, startBlock, streamMaxInFlight); err != nil {
		return err
	}

	for {
		frame, err := stream.Next()
		if err != nil {
			return err
		}
		switch frame.Kind {
		case FrameKindBlock:
			if !onBlockDone(frame.BlockHeight, frame.Histories) {
				return nil // callback requested to stop fetching
			}
			if err = stream.Ack(frame.BlockHeight); err != nil {
				return err
			}
		case FrameKindCaughtUp, FrameKindPong:
			// chain-tip notifications and heartbeat frames do not trigger the callback; keep waiting
		default:
			// unknown frame kind (new variant added by protocol evolution): ignore
		}
	}
}
