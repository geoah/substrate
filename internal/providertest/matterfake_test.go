package providertest

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/ecdh"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/hkdf"
	"crypto/hmac"
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"encoding/binary"
	"fmt"
	"maps"
	"math/big"
	"net"
	"net/netip"
	"slices"
	"strings"
	"sync"
	"testing"
)

const (
	// matterCode is what an app shows once it turned the pairing mode of a device here
	// on, and matterPasscode the number it holds. Matter's own examples use it.
	matterCode     = "3497-011-2332"
	matterPasscode = 20202021
)

// matterNode is a Matter bridge on a loopback UDP port, with things of several sorts
// behind it. It checks what a real one does, so an app that gets a step wrong gets no
// further.
type matterNode struct {
	t *testing.T

	mu   sync.Mutex
	at   netip.AddrPort
	conn *net.UDPConn
	// open is whether its pairing mode is on, and room how many apps it takes.
	open bool
	room int
	// fabrics is the apps it has, and next the one it is being paired with.
	fabrics []*matterFabric
	next    *matterFabric
	made    int
	setup   *matterSetup
	// sessions goes by the number it gave each, and opening by the app's own until
	// there is one.
	sessions map[uint16]*matterSession
	opening  map[string]*matterOpening
	// answers is what each message was answered, for one that is sent again.
	answers map[string][][]byte
	// lose is how many answers get lost on the way, late whether it says that a
	// message has arrived before it answers it, and cut whether nobody hears that it
	// ended a pairing, however often they ask.
	lose  int
	late  bool
	cut   bool
	count uint32
	says  map[matterPlace]any
	sent  []string
}

// matterPlace is where an attribute is.
type matterPlace struct{ endpoint, cluster, attribute int }

// matterFabric is one app that it has: the key that signs for it, the one that all in it
// share, and what the node proves itself with there.
type matterFabric struct {
	index       int
	label       string
	root, group []byte
	own         []byte
	key         *ecdsa.PrivateKey
	id, node    int
}

// matterSetup is one pairing under way.
type matterSetup struct {
	asked, told []byte
	theirs      uint16
	first       *big.Int
	second      *matterPoint
	public      []byte
	proves      []byte
	keys        []byte
}

// matterOpening is a session being opened by certificate.
type matterOpening struct {
	fabric      *matterFabric
	asked, told []byte
	theirs      uint16
	secret      []byte
	from, own   []byte
}

// matterSession is one that is open. A pairing's has no fabric.
type matterSession struct {
	fabric      *matterFabric
	id, theirs  uint16
	read, write []byte
	app, node   uint64
	// more is what is left of an answer that is too long for one message.
	more [][]byte
}

// edit changes the node from the next message on.
func (f *matterNode) edit(change func()) {
	f.mu.Lock()
	defer f.mu.Unlock()
	change()
}

// wantSent holds what it was set to since the last look to these.
func (f *matterNode) wantSent(t *testing.T, want ...string) {
	t.Helper()
	f.mu.Lock()
	defer f.mu.Unlock()
	if !slices.Equal(f.sent, want) {
		t.Fatalf("the device was set %q, want %q", f.sent, want)
	}
	f.sent = nil
}

// ---- what a message carries ----------------------------------------------------------

// matterFields is values by number, which Matter writes as a structure, and matterPath
// the same written as a list, as it does where something is.
type (
	matterFields map[int]any
	matterPath   map[int]any
)

// matterWrite is a value as Matter writes it, under its number where it has one.
func matterWrite(value any, number ...int) []byte {
	kind, body := byte(0), []byte(nil)
	switch v := value.(type) {
	case nil:
		kind = 0x14
	case bool:
		if kind = 0x08; v {
			kind = 0x09
		}
	case int:
		if kind = 0x06; v < 0 {
			kind = 0x02
		}
		body = binary.LittleEndian.AppendUint32(nil, uint32(int32(v)))
	case string:
		kind, body = 0x0C, append([]byte{byte(len(v))}, v...)
	case []byte:
		// As short as it goes: what is signed is what is written.
		if kind, body = 0x10, []byte{byte(len(v))}; len(v) > 255 {
			kind, body = 0x11, binary.LittleEndian.AppendUint16(nil, uint16(len(v)))
		}
		body = append(body, v...)
	case []any:
		kind = 0x16
		for _, one := range v {
			body = append(body, matterWrite(one)...)
		}
		body = append(body, 0x18)
	case matterPath:
		body = matterWrite(matterFields(v))[1:]
		kind = 0x17
	case matterFields:
		kind = 0x15
		for _, n := range slices.Sorted(maps.Keys(v)) {
			body = append(body, matterWrite(v[n], n)...)
		}
		body = append(body, 0x18)
	default:
		panic(fmt.Sprintf("Matter writes no %T", value))
	}
	if len(number) == 0 {
		return append([]byte{kind}, body...)
	}
	return append([]byte{0x20 | kind, byte(number[0])}, body...)
}

// matterRead is the value at the start of what was said, its number, and the rest. A
// list or a structure is its fields.
func matterRead(said []byte) (value any, number int, rest []byte) {
	form, kind := said[0]>>5, said[0]&31
	if said = said[1:]; form == 1 {
		number, said = int(said[0]), said[1:]
	}
	take := func(n int) []byte {
		out := said[:n]
		said = said[n:]
		return out
	}
	count := func(size int) (n int) {
		for i, b := range take(size) {
			n |= int(b) << (8 * i)
		}
		return n
	}
	switch size := 1 << (kind & 3); {
	case kind < 0x04:
		// A number that may be below 0.
		return count(size) << (64 - 8*size) >> (64 - 8*size), number, said
	case kind < 0x08:
		return count(size), number, said
	case kind < 0x0A:
		return kind == 0x09, number, said
	case kind == 0x14:
		return nil, number, said
	case kind >= 0x0C && kind < 0x10:
		return string(take(count(size))), number, said
	case kind >= 0x10 && kind < 0x14:
		return bytes.Clone(take(count(size))), number, said
	case kind == 0x15 || kind == 0x17:
		out := matterFields{}
		for said[0] != 0x18 {
			var one any
			var n int
			one, n, said = matterRead(said)
			out[n] = one
		}
		return out, number, said[1:]
	case kind == 0x16:
		out := []any{}
		for said[0] != 0x18 {
			var one any
			one, _, said = matterRead(said)
			out = append(out, one)
		}
		return out, number, said[1:]
	}
	panic(fmt.Sprintf("Matter says nothing by %#x", kind))
}

func matterFieldsOf(said []byte) matterFields {
	value, _, _ := matterRead(said)
	return value.(matterFields)
}

// matterBox seals one message, or opens it, and says what proves it: AES-CCM with a
// proof of sixteen bytes, which no package of Go's has.
func matterBox(key, nonce, said, beside []byte, opens bool) (out, proof []byte) {
	block, err := aes.NewCipher(key)
	if err != nil {
		panic(err)
	}
	first := append([]byte{1}, nonce...)
	out = make([]byte, len(said))
	stream := cipher.NewCTR(block, append(bytes.Clone(first), 0, 0))
	mask := make([]byte, 16)
	stream.XORKeyStream(mask, mask)
	stream.XORKeyStream(out, said)
	plain := said
	if opens {
		plain = out
	}
	chain := binary.BigEndian.AppendUint16(bytes.Clone(first), uint16(len(said)))
	if chain[0] = 0x39; len(beside) > 0 {
		chain[0] = 0x79
		chain = append(binary.BigEndian.AppendUint16(chain, uint16(len(beside))), beside...)
		chain = append(chain, make([]byte, -len(chain)&15)...)
	}
	chain = append(chain, plain...)
	chain = append(chain, make([]byte, -len(chain)&15)...)
	proof = make([]byte, 16)
	for ; len(chain) > 0; chain = chain[16:] {
		for i := range proof {
			proof[i] ^= chain[i]
		}
		block.Encrypt(proof, proof)
	}
	for i := range proof {
		proof[i] ^= mask[i]
	}
	return out, proof
}

func matterSeal(key, nonce, said, beside []byte) []byte {
	out, proof := matterBox(key, nonce, said, beside, false)
	return append(out, proof...)
}

// matterUnseal is what was sealed, nil where the key does not open it.
func matterUnseal(key, nonce, said, beside []byte) []byte {
	if len(said) < 16 {
		return nil
	}
	out, proof := matterBox(key, nonce, said[:len(said)-16], beside, true)
	if !bytes.Equal(proof, said[len(said)-16:]) {
		return nil
	}
	return out
}

// ---- arithmetic ------------------------------------------------------------------------

// matterPoint is a point of the curve P-256. Pairing adds them, which the packages of Go
// no longer do. nil is the one that adds nothing.
type matterPoint struct{ x, y *big.Int }

var (
	matterCurve = elliptic.P256().Params()
	matterBase  = &matterPoint{matterCurve.Gx, matterCurve.Gy}
	// The two points that a code is hidden behind (RFC 9383), the app's and the
	// device's.
	matterApps    = matterCompressed("02886e2f97ace46e55ba9dd7242579f2993b64e16ef3dcab95afd497333d8fa12f")
	matterDevices = matterCompressed("03d8bbd6c639c62937b04d997f38c3770719c629d7014d49a24b4f98baa1292b49")
)

func matterCompressed(digits string) *matterPoint {
	var raw []byte
	if _, err := fmt.Sscanf(digits, "%x", &raw); err != nil {
		panic(err)
	}
	x, y := elliptic.UnmarshalCompressed(elliptic.P256(), raw)
	return &matterPoint{x, y}
}

func (a *matterPoint) plus(b *matterPoint) *matterPoint {
	if a == nil {
		return b
	}
	if b == nil {
		return a
	}
	p := matterCurve.P
	over, under := new(big.Int).Sub(b.y, a.y), new(big.Int).Sub(b.x, a.x)
	if under.Sign() == 0 {
		if over.Sign() != 0 || a.y.Sign() == 0 {
			return nil
		}
		// The slope of the curve there, 3x²-3 over 2y.
		over.Mul(a.x, a.x).Sub(over, big.NewInt(1)).Mul(over, big.NewInt(3))
		under.Lsh(a.y, 1)
	}
	slope := over.Mul(over, under.ModInverse(under.Mod(under, p), p))
	x := new(big.Int).Mul(slope, slope)
	x.Sub(x, a.x).Sub(x, b.x).Mod(x, p)
	y := new(big.Int).Sub(a.x, x)
	y.Mul(y, slope).Sub(y, a.y).Mod(y, p)
	return &matterPoint{x, y}
}

func (a *matterPoint) times(n *big.Int) *matterPoint {
	var out *matterPoint
	for i := n.BitLen() - 1; i >= 0; i-- {
		if out = out.plus(out); n.Bit(i) == 1 {
			out = out.plus(a)
		}
	}
	return out
}

func (a *matterPoint) raw() []byte {
	return append(a.x.FillBytes(make([]byte, 32)), a.y.FillBytes(make([]byte, 32))...)
}

// written is a point as a message has it.
func (a *matterPoint) written() []byte { return append([]byte{4}, a.raw()...) }

func matterPointOf(raw []byte) *matterPoint {
	return &matterPoint{new(big.Int).SetBytes(raw[1:33]), new(big.Int).SetBytes(raw[33:])}
}

func matterSum(parts ...[]byte) []byte {
	sum := sha256.Sum256(bytes.Join(parts, nil))
	return sum[:]
}

func matterMAC(key []byte, parts ...[]byte) []byte {
	mac := hmac.New(sha256.New, key)
	for _, one := range parts {
		mac.Write(one)
	}
	return mac.Sum(nil)
}

func matterKey(secret, salt []byte, use string, size int) []byte {
	key, err := hkdf.Key(sha256.New, secret, salt, use, size)
	if err != nil {
		panic(err)
	}
	return key
}

func matterRandom(size int) []byte {
	out := make([]byte, size)
	_, _ = rand.Read(out)
	return out
}

func matterLong(n int) []byte { return binary.LittleEndian.AppendUint64(nil, uint64(n)) }

// ---- its way of talking ----------------------------------------------------------------

// The messages of a session, and those about what the node is.
const (
	matterArrived = 0x10
	matterStatus  = 0x40
)

// matterReport is the status that ends a step: how it went, and why.
func matterReport(general, why uint16) []byte {
	out := binary.LittleEndian.AppendUint16(nil, general)
	return binary.LittleEndian.AppendUint16(append(out, 0, 0, 0, 0), why)
}

// plug has it answer, at the port it had before.
func (f *matterNode) plug() {
	conn, err := net.ListenUDP("udp", net.UDPAddrFromAddrPort(netip.AddrPortFrom(netip.IPv6Loopback(), f.at.Port())))
	if err != nil {
		f.t.Fatal(err)
	}
	f.conn, f.at = conn, conn.LocalAddr().(*net.UDPAddr).AddrPort()
	go func() {
		buf := make([]byte, 2048)
		for {
			n, from, err := conn.ReadFromUDPAddrPort(buf)
			if err != nil {
				return
			}
			f.mu.Lock()
			f.hear(from, bytes.Clone(buf[:n]))
			f.mu.Unlock()
		}
	}()
}

func (f *matterNode) unplug() { _ = f.conn.Close() }

func (f *matterNode) hear(from netip.AddrPort, raw []byte) {
	id, count := binary.LittleEndian.Uint16(raw[1:]), binary.LittleEndian.Uint32(raw[4:])
	head, body, app := raw[:8], raw[8:], ""
	s := f.sessions[id]
	switch {
	case id == 0 && raw[0] == 4:
		app, body = string(raw[8:16]), raw[16:]
	case s == nil:
		// It knows no such session, and says nothing.
		return
	default:
		if body = matterUnseal(s.read, slices.Concat(raw[3:8], matterLong(int(s.app))), body, head); body == nil {
			f.t.Error("a message does not open")
			return
		}
	}
	flags, sort := body[0], body[1]
	talk, protocol, said := body[2:4], binary.LittleEndian.Uint16(body[4:]), body[6:]
	if flags&1 == 0 {
		f.t.Error("the app says that this side began the conversation")
	}
	if flags&2 != 0 {
		said = said[4:]
	}
	if protocol == 0 && sort == matterArrived {
		return
	}
	if protocol == 0 && sort == matterStatus {
		// The app is done, or gave up.
		if s != nil {
			delete(f.sessions, s.id)
		}
		if s != nil && s.fabric == nil {
			f.next = nil
		}
		return
	}
	once := fmt.Sprintf("%s %d %d", from, id, count)
	if before, again := f.answers[once]; again {
		f.send(from, before)
		return
	}
	about, as, answer, apps := uint16(0), byte(0), []byte(nil), len(f.fabrics)
	if s == nil {
		as, answer = f.channel(app, sort, said)
	} else {
		about, as, answer = f.model(s, sort, matterFieldsOf(said))
	}
	if f.cut && len(f.fabrics) > apps {
		f.answers[once] = nil
		return
	}
	message := func(flags byte, protocol uint16, sort byte, said []byte) []byte {
		f.count++
		body := binary.LittleEndian.AppendUint16(append([]byte{flags, sort}, talk...), protocol)
		if flags&2 != 0 {
			body = binary.LittleEndian.AppendUint32(body, count)
		}
		body = append(body, said...)
		if s == nil {
			head := binary.LittleEndian.AppendUint32([]byte{1, 0, 0, 0}, f.count)
			return slices.Concat(head, []byte(app), body)
		}
		head := binary.LittleEndian.AppendUint32([]byte{0, byte(s.theirs), byte(s.theirs >> 8), 0}, f.count)
		return append(head, matterSeal(s.write, slices.Concat(head[3:], matterLong(int(s.node))), body, head)...)
	}
	var answers [][]byte
	arrived := message(2, 0, matterArrived, nil)
	switch {
	case as == matterArrived && about == 0:
		answers = [][]byte{arrived}
	case f.late:
		answers = [][]byte{arrived, message(4, about, as, answer)}
	default:
		answers = [][]byte{message(6, about, as, answer)}
	}
	f.answers[once] = answers
	if f.lose > 0 {
		f.lose--
		return
	}
	f.send(from, answers)
}

func (f *matterNode) send(to netip.AddrPort, messages [][]byte) {
	for _, message := range messages {
		_, _ = f.conn.WriteToUDPAddrPort(message, to)
	}
}

// ---- opening a session -------------------------------------------------------------------

func (f *matterNode) opens(fabric *matterFabric, theirs uint16, id int, keys []byte, app, node int) {
	f.sessions[uint16(id)] = &matterSession{
		fabric: fabric, id: uint16(id), theirs: theirs, read: keys[:16], write: keys[16:32], app: uint64(app), node: uint64(node),
	}
}

// channel is a step of pairing, or of opening a session by certificate.
func (f *matterNode) channel(app string, sort byte, said []byte) (as byte, answer []byte) {
	fields := matterFieldsOf(said)
	number := func(n int) uint16 { v, _ := fields[n].(int); return uint16(v) }
	raw := func(n int) []byte { v, _ := fields[n].([]byte); return v }
	refused := func(why uint16) (byte, []byte) { return matterStatus, matterReport(1, why) }
	const invalid, stranger = 2, 1
	switch sort {
	case 0x20:
		if !f.open {
			return refused(invalid)
		}
		salt := matterRandom(16)
		known, err := pbkdf2.Key(sha256.New, string(binary.LittleEndian.AppendUint32(nil, matterPasscode)), salt, 1000, 80)
		if err != nil {
			f.t.Fatal(err)
		}
		half := func(part []byte) *big.Int { n := new(big.Int).SetBytes(part); return n.Mod(n, matterCurve.N) }
		f.made++
		f.setup = &matterSetup{
			asked: said, theirs: number(2), first: half(known[:40]), second: matterBase.times(half(known[40:])),
			told: matterWrite(matterFields{
				1: raw(1), 2: matterRandom(32), 3: f.made, 4: matterFields{1: 1000, 2: salt},
			}),
		}
		return 0x21, f.setup.told
	case 0x22:
		s, theirs, once := f.setup, matterPointOf(raw(1)), new(big.Int).SetBytes(matterRandom(31))
		hidden := matterApps.times(s.first)
		hidden = &matterPoint{hidden.x, new(big.Int).Sub(matterCurve.P, hidden.y)}
		s.public = matterBase.times(once).plus(matterDevices.times(s.first)).written()
		var all []byte
		for _, one := range [][]byte{
			matterSum([]byte("CHIP PAKE V1 Commissioning"), s.asked, s.told), nil, nil, matterApps.written(), matterDevices.written(),
			raw(1), s.public, theirs.plus(hidden).times(once).written(), s.second.times(once).written(), s.first.FillBytes(make([]byte, 32)),
		} {
			all = append(append(all, matterLong(len(one))...), one...)
		}
		secret := matterSum(all)
		s.proves = matterKey(secret[:16], nil, "ConfirmationKeys", 32)
		s.keys = matterKey(secret[16:], nil, "SessionKeys", 48)
		return 0x23, matterWrite(matterFields{1: s.public, 2: matterMAC(s.proves[16:], raw(1))})
	case 0x24:
		if !hmac.Equal(raw(1), matterMAC(f.setup.proves[:16], f.setup.public)) {
			f.t.Error("the app does not prove that it knows the code")
			return refused(invalid)
		}
		id, _ := matterFieldsOf(f.setup.told)[3].(int)
		f.opens(nil, f.setup.theirs, id, f.setup.keys, 0, 0)
		return matterStatus, matterReport(0, 0)
	case 0x30:
		for _, one := range append(slices.Clone(f.fabrics), f.next) {
			if one == nil || !bytes.Equal(raw(3), matterMAC(one.group, raw(1), one.root, matterLong(one.id), matterLong(one.node))) {
				continue
			}
			once, err := ecdh.P256().GenerateKey(rand.Reader)
			if err != nil {
				f.t.Fatal(err)
			}
			theirs, err := ecdh.P256().NewPublicKey(raw(4))
			if err != nil {
				f.t.Error(err)
				return refused(invalid)
			}
			secret, err := once.ECDH(theirs)
			if err != nil {
				f.t.Error(err)
				return refused(invalid)
			}
			chance, public := matterRandom(32), once.PublicKey().Bytes()
			key := matterKey(secret, slices.Concat(one.group, chance, public, matterSum(said)), "Sigma2", 16)
			r, v, err := ecdsa.Sign(rand.Reader, one.key, matterSum(matterWrite(matterFields{1: one.own, 3: public, 4: raw(4)})))
			if err != nil {
				f.t.Fatal(err)
			}
			proof := matterWrite(matterFields{1: one.own, 3: (&matterPoint{r, v}).raw(), 4: matterRandom(16)})
			f.made++
			told := matterWrite(matterFields{1: chance, 2: f.made, 3: public, 4: matterSeal(key, []byte("NCASE_Sigma2N"), proof, nil)})
			f.opening[app] = &matterOpening{one, said, told, number(2), secret, raw(4), public}
			return 0x31, told
		}
		return refused(stranger)
	case 0x32:
		s := f.opening[app]
		delete(f.opening, app)
		key := matterKey(s.secret, append(bytes.Clone(s.fabric.group), matterSum(s.asked, s.told)...), "Sigma3", 16)
		proof := matterFieldsOf(matterUnseal(key, []byte("NCASE_Sigma3N"), raw(1), nil))
		own, _ := proof[1].([]byte)
		signed, _ := proof[3].([]byte)
		who, public := matterFieldsOf(own)[6].(matterFields), matterFieldsOf(own)[9].([]byte)
		theirs, err := ecdsa.ParseUncompressedPublicKey(elliptic.P256(), public)
		if err != nil || !ecdsa.Verify(theirs, matterSum(matterWrite(matterFields{1: own, 3: s.from, 4: s.own})),
			new(big.Int).SetBytes(signed[:32]), new(big.Int).SetBytes(signed[32:])) || who[21] != s.fabric.id {
			f.t.Errorf("the app %v does not prove who it is (%v)", who, err)
			return refused(invalid)
		}
		id, _ := matterFieldsOf(s.told)[2].(int)
		f.opens(s.fabric, s.theirs, id, matterKey(
			s.secret, append(bytes.Clone(s.fabric.group), matterSum(s.asked, s.told, said)...), "SessionKeys", 48), who[17].(int), s.fabric.node)
		return matterStatus, matterReport(0, 0)
	}
	f.t.Errorf("a message about a session is of the sort %#x", sort)
	return refused(invalid)
}

// ---- what it is and does ----------------------------------------------------------------------

// model answers a message about what the node is.
func (f *matterNode) model(s *matterSession, sort byte, said matterFields) (protocol uint16, as byte, answer []byte) {
	switch sort {
	case 1:
		// The app has that part of an answer.
		if len(s.more) == 0 {
			return 0, matterArrived, nil
		}
	case 2:
		s.more = f.tells(s, said[0].([]any))
	case 6:
		one := said[2].([]any)[0].(matterFields)
		at := one[1].(matterFields)
		place := matterPlace{at[2].(int), at[3].(int), at[4].(int)}
		return 1, 7, matterWrite(matterFields{0: []any{matterFields{
			0: matterPath(at), 1: matterFields{0: f.takes(place, one[2])},
		}}, 255: 11})
	case 8:
		one := said[2].([]any)[0].(matterFields)
		at := one[0].(matterFields)
		fields, _ := one[1].(matterFields)
		as, back, status := f.does(s, at[0].(int), at[1].(int), at[2].(int), fields)
		told := matterFields{1: matterFields{0: matterPath(at), 1: matterFields{0: status}}}
		if back != nil {
			told = matterFields{0: matterFields{0: matterPath{0: at[0], 1: at[1], 2: as}, 1: back}}
		}
		return 1, 9, matterWrite(matterFields{0: false, 1: []any{told}, 255: 11})
	default:
		f.t.Errorf("a message about the device is of the sort %d", sort)
		return 1, 1, matterWrite(matterFields{0: 1, 255: 11})
	}
	answer, s.more = s.more[0], s.more[1:]
	return 1, 5, answer
}

// tells is what it says of attributes, in as many messages as that takes. A long list
// goes out one item after the other.
func (f *matterNode) tells(s *matterSession, wanted []any) [][]byte {
	if s.fabric == nil {
		f.t.Error("it is read over the session of a pairing")
	}
	f.says[matterPlace{0, 0x3E, 5}] = s.fabric.index
	var all []any
	for _, one := range wanted {
		at := one.(matterFields)
		found := false
		for _, place := range slices.SortedFunc(maps.Keys(f.says), func(a, b matterPlace) int { return a.endpoint - b.endpoint }) {
			if at[2] != nil && at[2] != place.endpoint || at[3] != place.cluster || at[4] != place.attribute {
				continue
			}
			found = true
			where := matterPath{2: place.endpoint, 3: place.cluster, 4: place.attribute}
			value := f.says[place]
			items, _ := value.([]any)
			if len(items) > 2 {
				value = []any{}
			} else {
				items = nil
			}
			all = append(all, matterFields{1: matterFields{0: 1, 1: where, 2: value}})
			for _, item := range items {
				where := maps.Clone(where)
				where[5] = nil
				all = append(all, matterFields{1: matterFields{0: 1, 1: where, 2: item}})
			}
		}
		if !found && at[2] != nil {
			all = append(all, matterFields{0: matterFields{0: matterPath(at), 1: matterFields{0: 0x86}}})
		}
	}
	var out [][]byte
	for part := range slices.Chunk(all, 30) {
		out = append(out, matterWrite(matterFields{1: part, 3: true, 255: 11}))
	}
	last := matterFields{4: true, 255: 11}
	if f.late {
		// It says nothing of whether it wants to hear that it has arrived.
		delete(last, 4)
	}
	return append(out, matterWrite(last))
}

// away is whether a device behind the bridge is out of its reach.
func (f *matterNode) away(endpoint int) bool {
	return f.says[matterPlace{endpoint, 0x39, 0x11}] == false
}

// takes has an attribute be something, and answers Matter's status for how that went.
func (f *matterNode) takes(at matterPlace, value any) int {
	if _, has := f.says[at]; !has || f.away(at.endpoint) {
		return 0x94
	}
	if at.cluster == 0x201 && at.attribute != 0x1C {
		least, most := f.says[matterPlace{at.endpoint, 0x201, 0x15}].(int), f.says[matterPlace{at.endpoint, 0x201, 0x16}].(int)
		if value.(int) < least || value.(int) > most {
			return 0x87
		}
	}
	f.sent = append(f.sent, fmt.Sprintf("%d %X.%X=%v", at.endpoint, at.cluster, at.attribute, value))
	f.says[at] = value
	return 0
}

// does carries a command out. Some have an answer of their own.
func (f *matterNode) does(s *matterSession, endpoint, cluster, command int, fields matterFields) (as int, answer matterFields, status int) {
	if s.fabric == nil && cluster != 0x30 && cluster != 0x3E {
		f.t.Errorf("the session of a pairing is used for the cluster %#x", cluster)
		return 0, nil, 0x7E
	}
	raw := func(n int) []byte { v, _ := fields[n].([]byte); return v }
	set := func(attribute int, value any) { f.says[matterPlace{endpoint, cluster, attribute}] = value }
	if _, has := f.says[matterPlace{endpoint, 0x1D, 0}]; !has || f.away(endpoint) {
		return 0, nil, 0x94
	}
	if cluster != 0x30 && cluster != 0x3E {
		said := fmt.Sprintf("%d %X/%X", endpoint, cluster, command)
		for _, n := range slices.Sorted(maps.Keys(fields)) {
			said += fmt.Sprintf(" %v", fields[n])
		}
		f.sent = append(f.sent, said)
	}
	switch cluster<<8 | command {
	case 0x3000:
		// It undoes what follows unless that is over in time.
		f.next = &matterFabric{index: len(f.fabrics) + 1}
		return 1, matterFields{0: 0, 1: ""}, 0
	case 0x3E04:
		key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
		if err != nil {
			f.t.Fatal(err)
		}
		asked, err := x509.CreateCertificateRequest(rand.Reader, &x509.CertificateRequest{}, key)
		if err != nil {
			f.t.Fatal(err)
		}
		f.next.key = key
		return 5, matterFields{0: matterWrite(matterFields{1: asked, 2: raw(0)}), 1: make([]byte, 64)}, 0
	case 0x3E0B:
		f.next.root = matterFieldsOf(raw(0))[9].([]byte)
		return 0, nil, 0
	case 0x3E06:
		if len(f.fabrics) >= f.room {
			return 8, matterFields{0: 5}, 0
		}
		n, own := f.next, matterFieldsOf(raw(0))
		who := own[6].(matterFields)
		if public, err := n.key.PublicKey.Bytes(); err != nil || !bytes.Equal(own[9].([]byte), public) {
			f.t.Errorf("the certificate is for another key (%v)", err)
			return 8, matterFields{0: 1}, 0
		}
		n.own, n.node, n.id = raw(0), who[17].(int), who[21].(int)
		all := matterKey(n.root[1:], binary.BigEndian.AppendUint64(nil, uint64(n.id)), "CompressedFabric", 8)
		n.group = matterKey(raw(2), all, "GroupKey v1.0", 16)
		return 8, matterFields{0: 0, 1: n.index}, 0
	case 0x3004:
		if s.fabric == nil || s.fabric != f.next {
			f.t.Error("the pairing ends over a session that is not the app's")
			return 5, matterFields{0: 3, 1: ""}, 0
		}
		f.fabrics, f.next, f.open = append(f.fabrics, f.next), nil, false
		return 5, matterFields{0: 0, 1: ""}, 0
	case 0x3E09:
		s.fabric.label, _ = fields[0].(string)
		return 8, matterFields{0: 0}, 0
	case 0x3E0A:
		f.fabrics = slices.DeleteFunc(f.fabrics, func(one *matterFabric) bool { return one.index == fields[0] })
		return 8, matterFields{0: 0}, 0
	case 0x0600, 0x0601:
		set(0, command == 1)
	case 0x0800:
		set(0, fields[0])
	case 0x3_0007:
		set(3, fields[0])
		set(4, fields[1])
		set(8, 1)
	case 0x3_000A:
		set(7, fields[0])
		set(8, 2)
	case 0x1_0205:
		// It is on its way, and not there yet.
	case 0x5400, 0x5500:
		if words, stuck := f.says[matterPlace{endpoint, 0x61, 5}].(matterFields); stuck && words[0] != 0 {
			return 1, matterFields{0: 3, 1: "The brush is jammed"}, 0
		}
		set(1, fields[0])
		return 1, matterFields{0: 0, 1: ""}, 0
	default:
		f.t.Errorf("the endpoint %d is asked for the command %#x of the cluster %#x", endpoint, command, cluster)
		return 0, nil, 0x81
	}
	return 0, nil, 0
}

// ---- a bridge ------------------------------------------------------------------------------------

func newMatterNode(t *testing.T) *matterNode {
	t.Helper()
	f := &matterNode{
		t: t, room: 5, sessions: map[uint16]*matterSession{}, opening: map[string]*matterOpening{}, answers: map[string][][]byte{},
		says: map[matterPlace]any{},
	}
	for endpoint, one := range map[int]struct {
		types, parts []int
		says         map[int]matterFields
	}{
		0: {types: []int{0x16}, parts: []int{1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12}, says: map[int]matterFields{
			0x28: {1: "Example Makers", 3: "EX-HUB", 5: "Hall hub", 0x0A: "1.2.3"},
		}},
		// The third is a zone, whose lamps are each in a room as well.
		1: {types: []int{0x0E}, parts: []int{2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12}, says: map[int]matterFields{0x25: {1: []any{
			matterFields{0: 1, 1: "Living room", 2: 1, 3: []any{2, 3}},
			matterFields{0: 2, 1: "Hall", 2: 1, 3: []any{6, 10}},
			matterFields{0: 3, 1: "Downstairs", 2: 2, 3: []any{2, 3, 6}},
		}}}},
		2: {types: []int{0x010D, 0x13}, says: map[int]matterFields{
			0x39: matterThing("Reading lamp", "EX-BULB"), 0x06: {0: true}, 0x08: {0: 127, 3: 254},
			0x0300: {3: 24939, 4: 24701, 7: 370, 8: 2, 0x400B: 153, 0x400C: 500},
		}},
		3: {types: []int{0x010A, 0x13, 0x0510}, says: map[int]matterFields{
			0x39: matterThing("Kettle", "EX-PLUG"), 0x06: {0: false}, 0x90: {4: 230100, 5: 5, 8: 1234}, 0x91: {1: matterFields{0: 12345678}},
		}},
		4: {types: []int{0x0202, 0x13}, says: map[int]matterFields{
			0x39: matterThing("Bedroom blind", "EX-BLIND"), 0x0102: {0: 8, 0x0E: 2500, 0x0F: 0},
		}},
		5: {types: []int{0x15, 0x13, 0x11}, says: map[int]matterFields{
			0x39: matterThing("Back door", "EX-ENTRY"), 0x45: {0: true}, 0x2F: {0x0C: 150, 0x0E: 0},
		}},
		// One that is three: what it measures is on parts of its own.
		6: {types: []int{0x13}, parts: []int{7, 8, 9}, says: map[int]matterFields{0x39: matterThing("Landing", "EX-SENSE")}},
		7: {types: []int{0x0302}, says: map[int]matterFields{0x0402: {0: -250}}},
		8: {types: []int{0x0307}, says: map[int]matterFields{0x0405: {0: 4810}}},
		9: {types: []int{0x0107}, says: map[int]matterFields{0x0406: {0: 1}}},
		10: {types: []int{0x0301, 0x13}, says: map[int]matterFields{
			0x39:   matterThing("Radiator", "EX-VALVE"),
			0x0201: {0: 1980, 0x12: 2050, 0x15: 500, 0x16: 3000, 0x1C: 4, 0x29: 1},
		}},
		11: {types: []int{0x0A, 0x13}, says: map[int]matterFields{0x39: matterThing("Front door", "EX-LOCK"), 0x0101: {0: 1}}},
		12: {types: []int{0x74, 0x13}, says: map[int]matterFields{
			0x39: matterThing("Robot", "EX-VACUUM"), 0x54: {0: []any{
				matterFields{0: "Idle", 1: 0, 2: []any{matterFields{1: 0x4000}}}, matterFields{0: "Cleaning", 1: 1, 2: []any{matterFields{1: 0x4001}}},
			}, 1: 0},
			0x55: {0: []any{
				matterFields{0: "Vacuum", 1: 1, 2: []any{matterFields{1: 0x4001}}}, matterFields{0: "Mop", 1: 2, 2: []any{matterFields{1: 0x4002}}},
			}, 1: 1},
			0x61: {3: []any{matterFields{0: 0}, matterFields{0: 1}, matterFields{0: 66}, matterFields{0: 128, 1: "Washing its mop"}}, 4: 66, 5: matterFields{0: 0}},
		}},
	} {
		types, clusters, parts := []any{}, []any{}, []any{}
		for _, code := range one.types {
			types = append(types, matterFields{0: code, 1: 1})
		}
		for _, n := range one.parts {
			parts = append(parts, n)
		}
		for cluster, has := range one.says {
			clusters = append(clusters, cluster)
			for attribute, value := range has {
				f.says[matterPlace{endpoint, cluster, attribute}] = value
			}
		}
		for attribute, value := range map[int]any{0: types, 1: clusters, 3: parts} {
			f.says[matterPlace{endpoint, 0x1D, attribute}] = value
		}
	}
	f.plug()
	t.Cleanup(f.unplug)
	return f
}

// matterThing is what a bridge says of one device behind it.
func matterThing(name, model string) matterFields {
	return matterFields{1: "Example Makers", 3: model, 5: name, 0x11: true}
}

// label is what the app it was paired with last calls itself there.
func (f *matterNode) label() string {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []string
	for _, one := range f.fabrics {
		out = append(out, one.label)
	}
	return strings.Join(out, ", ")
}
