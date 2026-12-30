/**
 * @file argon2.go
 * @brief Pure-Go RFC 9106 Argon2 (Argon2d, Argon2i, Argon2id) key derivation with x/crypto SIMD fast path
 *        and register-unrolled BlaMka G/P block compression.
 * @license MIT NO Anthropic License
 */
package keepass

import (
	"encoding/binary"
	"errors"
	"math/bits"
	"sync"

	"golang.org/x/crypto/argon2"
	"golang.org/x/crypto/blake2b"
)

const (
	argon2d  uint32 = 0
	argon2i  uint32 = 1
	argon2id uint32 = 2

	argon2Version10 uint32 = 0x10
	argon2Version13 uint32 = 0x13

	argon2SyncPoints = 4
	argon2BlockWords = 128 // 1024 bytes / 8 bytes per uint64

	// Resource bounds supporting standard KeePass 2.x / KeePassXC / Strongbox vaults
	// (including high-iteration low-memory benchmarks and multi-GiB vaults) while bounding
	// worst-case memory and total CPU*RAM work against malformed headers.
	maxArgon2MemoryKiB   uint32 = 4 << 20 // 4 GiB (4,194,304 KiB)
	maxArgon2Iterations  uint32 = 100_000
	maxArgon2Parallelism uint32 = 255
	maxArgon2WorkKiB     uint64 = 64 << 20 // 64 GiB-passes upper work product
)

type argon2Block [argon2BlockWords]uint64

// deriveArgon2Key implements RFC 9106 Argon2 for Argon2d, Argon2i, and Argon2id
// across both version 0x10 and version 0x13, supporting optional secret and associated data.
// When version 0x13 Argon2id/Argon2i uses standard 4*P-aligned memory without secret/AAD,
// it dispatches to golang.org/x/crypto/argon2 to utilize platform assembly optimizations.
func deriveArgon2Key(
	mode uint32,
	version uint32,
	password, salt, secret, aad []byte,
	timeCost uint32,
	memoryKiB uint32,
	threads uint8,
	keyLen uint32,
) ([]byte, error) {
	if canUseXCryptoArgon2(mode, version, secret, aad, timeCost, memoryKiB, threads, keyLen) {
		if mode == argon2id {
			return argon2.IDKey(password, salt, timeCost, memoryKiB, threads, keyLen), nil
		}
		return argon2.Key(password, salt, timeCost, memoryKiB, threads, keyLen), nil
	}
	return deriveArgon2KeyPureGo(mode, version, password, salt, secret, aad, timeCost, memoryKiB, threads, keyLen)
}

func canUseXCryptoArgon2(
	mode, version uint32,
	secret, aad []byte,
	timeCost, memoryKiB uint32,
	threads uint8,
	keyLen uint32,
) bool {
	if version != argon2Version13 || (mode != argon2id && mode != argon2i) {
		return false
	}
	if len(secret) != 0 || len(aad) != 0 {
		return false
	}
	if timeCost == 0 || timeCost > maxArgon2Iterations || threads == 0 || keyLen < 4 {
		return false
	}
	if memoryKiB == 0 || memoryKiB > maxArgon2MemoryKiB {
		return false
	}
	if uint64(memoryKiB)*uint64(timeCost) > maxArgon2WorkKiB {
		return false
	}
	lanes := uint32(threads)
	// x/crypto/argon2 writes the rounded block count into H0 rather than raw memoryKiB,
	// so it matches RFC 9106 / libargon2 bit-for-bit whenever memoryKiB >= 8*P and 4*P divides memoryKiB.
	return memoryKiB >= 8*lanes && memoryKiB%(4*lanes) == 0
}

func deriveArgon2KeyPureGo(
	mode uint32,
	version uint32,
	password, salt, secret, aad []byte,
	timeCost uint32,
	memoryKiB uint32,
	threads uint8,
	keyLen uint32,
) ([]byte, error) {
	if timeCost == 0 {
		return nil, errors.New("keepass: argon2 time cost must be greater than zero")
	}
	if threads == 0 {
		return nil, errors.New("keepass: argon2 parallelism must be greater than zero")
	}
	if keyLen < 4 {
		return nil, errors.New("keepass: argon2 output key length must be at least 4 bytes")
	}
	if version != argon2Version10 && version != argon2Version13 {
		return nil, errors.New("keepass: unsupported argon2 version")
	}
	if mode != argon2d && mode != argon2i && mode != argon2id {
		return nil, errors.New("keepass: unsupported argon2 mode")
	}
	if memoryKiB == 0 || memoryKiB > maxArgon2MemoryKiB || timeCost > maxArgon2Iterations {
		return nil, errors.New("keepass: argon2 resource parameters exceed safety bounds")
	}
	if uint64(memoryKiB)*uint64(timeCost) > maxArgon2WorkKiB {
		return nil, errors.New("keepass: argon2 combined memory*iterations work exceeds safety bounds")
	}

	// RFC 9106 Section 3.1: adjust memory to be at least 8*p and a multiple of 4*p blocks.
	lanes := uint32(threads)
	minBlocks := uint32(2*argon2SyncPoints) * lanes
	memBlocks := memoryKiB
	if memBlocks < minBlocks {
		memBlocks = minBlocks
	}
	segLen := memBlocks / (lanes * argon2SyncPoints)
	laneLen := segLen * argon2SyncPoints
	memBlocks = laneLen * lanes

	h0 := argon2InitHash(password, salt, secret, aad, timeCost, memoryKiB, lanes, keyLen, mode, version)
	blocks := make([]argon2Block, memBlocks)
	defer clear(blocks)
	argon2InitBlocks(&h0, blocks, lanes, laneLen)
	clear(h0[:])
	argon2ProcessBlocks(blocks, timeCost, lanes, laneLen, segLen, mode, version)
	return argon2ExtractHash(blocks, lanes, laneLen, keyLen), nil
}

func argon2InitHash(
	password, salt, secret, aad []byte,
	timeCost, memBlocks, lanes, keyLen, mode, version uint32,
) [blake2b.Size + 8]byte {
	h, _ := blake2b.New512(nil)
	var params [24]byte
	binary.LittleEndian.PutUint32(params[0:4], lanes)
	binary.LittleEndian.PutUint32(params[4:8], keyLen)
	binary.LittleEndian.PutUint32(params[8:12], memBlocks)
	binary.LittleEndian.PutUint32(params[12:16], timeCost)
	binary.LittleEndian.PutUint32(params[16:20], version)
	binary.LittleEndian.PutUint32(params[20:24], mode)
	h.Write(params[:])

	var lenBuf [4]byte
	binary.LittleEndian.PutUint32(lenBuf[:], uint32(len(password)))
	h.Write(lenBuf[:])
	h.Write(password)

	binary.LittleEndian.PutUint32(lenBuf[:], uint32(len(salt)))
	h.Write(lenBuf[:])
	h.Write(salt)

	binary.LittleEndian.PutUint32(lenBuf[:], uint32(len(secret)))
	h.Write(lenBuf[:])
	h.Write(secret)

	binary.LittleEndian.PutUint32(lenBuf[:], uint32(len(aad)))
	h.Write(lenBuf[:])
	h.Write(aad)

	var h0 [blake2b.Size + 8]byte
	h.Sum(h0[:0])
	return h0
}

func argon2InitBlocks(h0 *[blake2b.Size + 8]byte, blocks []argon2Block, lanes, laneLen uint32) {
	var buf [1024]byte
	for lane := uint32(0); lane < lanes; lane++ {
		binary.LittleEndian.PutUint32(h0[blake2b.Size+4:], lane)

		binary.LittleEndian.PutUint32(h0[blake2b.Size:], 0)
		blake2bHashVar(buf[:], h0[:])
		b0 := &blocks[lane*laneLen]
		for i := range b0 {
			b0[i] = binary.LittleEndian.Uint64(buf[i*8:])
		}

		binary.LittleEndian.PutUint32(h0[blake2b.Size:], 1)
		blake2bHashVar(buf[:], h0[:])
		b1 := &blocks[lane*laneLen+1]
		for i := range b1 {
			b1[i] = binary.LittleEndian.Uint64(buf[i*8:])
		}
	}
}

var zeroArgon2Block argon2Block

func argon2ProcessSliceLane(
	blocks []argon2Block,
	pass, slice, lane, timeCost, lanes, laneLen, segLen, mode, version uint32,
	scratch *argon2Block,
) {
	var addresses, inBlock argon2Block
	dataIndependent := mode == argon2i || (mode == argon2id && pass == 0 && slice < argon2SyncPoints/2)
	if dataIndependent {
		inBlock[0] = uint64(pass)
		inBlock[1] = uint64(lane)
		inBlock[2] = uint64(slice)
		inBlock[3] = uint64(len(blocks))
		inBlock[4] = uint64(timeCost)
		inBlock[5] = uint64(mode)
	}

	index := uint32(0)
	if pass == 0 && slice == 0 {
		index = 2
		if dataIndependent {
			inBlock[6]++
			argon2Compress(&addresses, &inBlock, &zeroArgon2Block, false, scratch)
			argon2Compress(&addresses, &addresses, &zeroArgon2Block, false, scratch)
		}
	}

	xorOut := pass > 0 && version == argon2Version13
	laneBase := lane * laneLen
	offset := laneBase + slice*segLen + index
	for index < segLen {
		prevOffset := offset - 1
		if index == 0 && slice == 0 {
			prevOffset = laneBase + laneLen - 1
		}

		var random uint64
		if dataIndependent {
			if index%argon2BlockWords == 0 {
				inBlock[6]++
				argon2Compress(&addresses, &inBlock, &zeroArgon2Block, false, scratch)
				argon2Compress(&addresses, &addresses, &zeroArgon2Block, false, scratch)
			}
			random = addresses[index%argon2BlockWords]
		} else {
			random = blocks[prevOffset][0]
		}

		refLane := uint32(random>>32) % lanes
		if pass == 0 && slice == 0 {
			refLane = lane
		}
		refIndex := argon2IndexAlpha(uint32(random), lanes, laneLen, segLen, pass, slice, index, refLane == lane)
		refOffset := refLane*laneLen + refIndex

		argon2Compress(&blocks[offset], &blocks[prevOffset], &blocks[refOffset], xorOut, scratch)

		index++
		offset++
	}
}

type argon2SliceJob struct {
	pass  uint32
	slice uint32
}

func argon2ProcessBlocks(
	blocks []argon2Block,
	timeCost, lanes, laneLen, segLen uint32,
	mode, version uint32,
) {
	if lanes == 1 {
		var scratch argon2Block
		for pass := uint32(0); pass < timeCost; pass++ {
			for slice := uint32(0); slice < argon2SyncPoints; slice++ {
				argon2ProcessSliceLane(blocks, pass, slice, 0, timeCost, 1, laneLen, segLen, mode, version, &scratch)
			}
		}
		clear(scratch[:])
		return
	}

	// Reuse persistent lane worker goroutines across all passes * 4 sync points.
	workerCount := int(lanes - 1)
	jobChs := make([]chan argon2SliceJob, workerCount)
	var doneWG sync.WaitGroup
	var exitWG sync.WaitGroup
	exitWG.Add(workerCount)

	for w := 0; w < workerCount; w++ {
		ch := make(chan argon2SliceJob, 1)
		jobChs[w] = ch
		workerLane := uint32(w + 1)
		go func(laneID uint32, jobs <-chan argon2SliceJob) {
			defer exitWG.Done()
			var scratch argon2Block
			defer clear(scratch[:])
			for job := range jobs {
				argon2ProcessSliceLane(blocks, job.pass, job.slice, laneID, timeCost, lanes, laneLen, segLen, mode, version, &scratch)
				doneWG.Done()
			}
		}(workerLane, ch)
	}

	var mainScratch argon2Block
	for pass := uint32(0); pass < timeCost; pass++ {
		for slice := uint32(0); slice < argon2SyncPoints; slice++ {
			doneWG.Add(workerCount)
			job := argon2SliceJob{pass: pass, slice: slice}
			for w := 0; w < workerCount; w++ {
				jobChs[w] <- job
			}
			argon2ProcessSliceLane(blocks, pass, slice, 0, timeCost, lanes, laneLen, segLen, mode, version, &mainScratch)
			doneWG.Wait()
		}
	}
	clear(mainScratch[:])

	for w := 0; w < workerCount; w++ {
		close(jobChs[w])
	}
	exitWG.Wait()
}

func argon2IndexAlpha(
	rand32 uint32,
	_, laneLen, segLen, pass, slice, index uint32,
	sameLane bool,
) uint32 {
	var refAreaSize uint32
	if pass == 0 {
		if slice == 0 {
			refAreaSize = index - 1
		} else if sameLane {
			refAreaSize = slice*segLen + index - 1
		} else {
			refAreaSize = slice * segLen
			if index == 0 {
				refAreaSize--
			}
		}
	} else if sameLane {
		refAreaSize = laneLen - segLen + index - 1
	} else {
		refAreaSize = laneLen - segLen
		if index == 0 {
			refAreaSize--
		}
	}

	relPos := uint64(rand32)
	relPos = (relPos * relPos) >> 32
	relPos = uint64(refAreaSize) - 1 - ((uint64(refAreaSize) * relPos) >> 32)

	startPos := uint32(0)
	if pass != 0 && slice != argon2SyncPoints-1 {
		startPos = (slice + 1) * segLen
	}
	res := startPos + uint32(relPos)
	if res >= laneLen {
		res -= laneLen
	}
	return res
}

func argon2ExtractHash(blocks []argon2Block, lanes, laneLen, keyLen uint32) []byte {
	final := blocks[laneLen-1]
	for lane := uint32(1); lane < lanes; lane++ {
		last := &blocks[lane*laneLen+laneLen-1]
		for i := range final {
			final[i] ^= last[i]
		}
	}
	var raw [1024]byte
	for i, w := range final {
		binary.LittleEndian.PutUint64(raw[i*8:], w)
	}
	out := make([]byte, keyLen)
	blake2bHashVar(out, raw[:])
	return out
}

// blake2bHashVar implements the RFC 9106 variable-length hash function H'.
func blake2bHashVar(out, in []byte) {
	var lenBuf [4]byte
	binary.LittleEndian.PutUint32(lenBuf[:], uint32(len(out)))

	if len(out) <= blake2b.Size {
		h, _ := blake2b.New(len(out), nil)
		h.Write(lenBuf[:])
		h.Write(in)
		h.Sum(out[:0])
		return
	}

	var v [blake2b.Size]byte
	h, _ := blake2b.New512(nil)
	h.Write(lenBuf[:])
	h.Write(in)
	h.Sum(v[:0])
	copy(out[:blake2b.Size/2], v[:blake2b.Size/2])

	pos := blake2b.Size / 2
	for len(out)-pos > blake2b.Size {
		v = blake2b.Sum512(v[:])
		copy(out[pos:pos+blake2b.Size/2], v[:blake2b.Size/2])
		pos += blake2b.Size / 2
	}

	rem := len(out) - pos
	hRem, _ := blake2b.New(rem, nil)
	hRem.Write(v[:])
	hRem.Sum(out[pos:pos])
}

func fBlaMka(x, y uint64) uint64 {
	return x + y + 2*(uint64(uint32(x))*uint64(uint32(y)))
}

func blamkaG4(a, b, c, d uint64) (uint64, uint64, uint64, uint64) {
	a = fBlaMka(a, b)
	d = bits.RotateLeft64(d^a, -32)
	c = fBlaMka(c, d)
	b = bits.RotateLeft64(b^c, -24)
	a = fBlaMka(a, b)
	d = bits.RotateLeft64(d^a, -16)
	c = fBlaMka(c, d)
	b = bits.RotateLeft64(b^c, -63)
	return a, b, c, d
}

func argon2Compress(dst, prev, ref *argon2Block, xorOut bool, z *argon2Block) {
	// Row-wise permutation P on 8 groups of 16 uint64 words using 4-register inlined blamkaG4
	// (fitting within amd64/arm64 integer ABI registers with zero call overhead or stack spills).
	for i := 0; i < 128; i += 16 {
		row := (*[16]uint64)(z[i : i+16])
		pRow := (*[16]uint64)(prev[i : i+16])
		rRow := (*[16]uint64)(ref[i : i+16])
		v0, v1, v2, v3 := pRow[0]^rRow[0], pRow[1]^rRow[1], pRow[2]^rRow[2], pRow[3]^rRow[3]
		v4, v5, v6, v7 := pRow[4]^rRow[4], pRow[5]^rRow[5], pRow[6]^rRow[6], pRow[7]^rRow[7]
		v8, v9, v10, v11 := pRow[8]^rRow[8], pRow[9]^rRow[9], pRow[10]^rRow[10], pRow[11]^rRow[11]
		v12, v13, v14, v15 := pRow[12]^rRow[12], pRow[13]^rRow[13], pRow[14]^rRow[14], pRow[15]^rRow[15]

		v0, v4, v8, v12 = blamkaG4(v0, v4, v8, v12)
		v1, v5, v9, v13 = blamkaG4(v1, v5, v9, v13)
		v2, v6, v10, v14 = blamkaG4(v2, v6, v10, v14)
		v3, v7, v11, v15 = blamkaG4(v3, v7, v11, v15)

		v0, v5, v10, v15 = blamkaG4(v0, v5, v10, v15)
		v1, v6, v11, v12 = blamkaG4(v1, v6, v11, v12)
		v2, v7, v8, v13 = blamkaG4(v2, v7, v8, v13)
		v3, v4, v9, v14 = blamkaG4(v3, v4, v9, v14)

		row[0], row[1], row[2], row[3] = v0, v1, v2, v3
		row[4], row[5], row[6], row[7] = v4, v5, v6, v7
		row[8], row[9], row[10], row[11] = v8, v9, v10, v11
		row[12], row[13], row[14], row[15] = v12, v13, v14, v15
	}

	// Column-wise permutation P on 8 groups of 8x2 uint64 words directly in local variables.
	for col := 0; col < 16; col += 2 {
		v0, v1 := z[0+col], z[1+col]
		v2, v3 := z[16+col], z[17+col]
		v4, v5 := z[32+col], z[33+col]
		v6, v7 := z[48+col], z[49+col]
		v8, v9 := z[64+col], z[65+col]
		v10, v11 := z[80+col], z[81+col]
		v12, v13 := z[96+col], z[97+col]
		v14, v15 := z[112+col], z[113+col]

		v0, v4, v8, v12 = blamkaG4(v0, v4, v8, v12)
		v1, v5, v9, v13 = blamkaG4(v1, v5, v9, v13)
		v2, v6, v10, v14 = blamkaG4(v2, v6, v10, v14)
		v3, v7, v11, v15 = blamkaG4(v3, v7, v11, v15)

		v0, v5, v10, v15 = blamkaG4(v0, v5, v10, v15)
		v1, v6, v11, v12 = blamkaG4(v1, v6, v11, v12)
		v2, v7, v8, v13 = blamkaG4(v2, v7, v8, v13)
		v3, v4, v9, v14 = blamkaG4(v3, v4, v9, v14)

		z[0+col], z[1+col] = v0, v1
		z[16+col], z[17+col] = v2, v3
		z[32+col], z[33+col] = v4, v5
		z[48+col], z[49+col] = v6, v7
		z[64+col], z[65+col] = v8, v9
		z[80+col], z[81+col] = v10, v11
		z[96+col], z[97+col] = v12, v13
		z[112+col], z[113+col] = v14, v15
	}

	// Note carefully: dst may alias prev or ref (e.g. `argon2Compress(&addresses, &addresses, ...)`),
	// so compute `prev[i] ^ ref[i] ^ z[i]` cleanly per word before writing `dst[i]`.
	if xorOut {
		for i := 0; i < 128; i++ {
			dst[i] ^= prev[i] ^ ref[i] ^ z[i]
		}
	} else {
		for i := 0; i < 128; i++ {
			dst[i] = prev[i] ^ ref[i] ^ z[i]
		}
	}
}
