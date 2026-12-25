package providertest

import (
	"bufio"
	"bytes"
	"cmp"
	"crypto/ecdh"
	"crypto/ed25519"
	"crypto/hkdf"
	"crypto/rand"
	"crypto/sha512"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"math"
	"math/big"
	"net"
	"net/http"
	"net/netip"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"

	"golang.org/x/crypto/chacha20poly1305"
)

// homekitCode is what is printed on every accessory here.
const homekitCode = "482-15-906"

// srpPrime is the 3072-bit group of RFC 5054, which HomeKit pairs in.
var srpPrime, _ = new(big.Int).SetString(
	"FFFFFFFFFFFFFFFFC90FDAA22168C234C4C6628B80DC1CD129024E088A67CC74020BBEA63B139B22514A08798E3404DDEF9519B3CD3A431B"+
		"302B0A6DF25F14374FE1356D6D51C245E485B576625E7EC6F44C42E9A637ED6B0BFF5CB6F406B7EDEE386BFB5A899FA5AE9F24117C4B1FE6"+
		"49286651ECE45B3DC2007CB8A163BF0598DA48361C55D39A69163FA8FD24CF5F83655D23DCA3AD961C62F356208552BB9ED529077096966D"+
		"670C354E4ABC9804F1746C08CA18217C32905E462E36CE3BE39E772C180E86039B2783A2EC07A28FB5C55DF06F4C52C9DE2BCBF695581718"+
		"3995497CEA956AE515D2261898FA051015728E5A8AAAC42DAD33170D04507A33A85521ABDF1CBA64ECFB850458DBEF0A8AEA71575D060C7D"+
		"B3970F85A6E1E4C7ABF5AE8CDB0933D71E8C94E04A25619DCEE3D2261AD2EE6BF12FFA06D98A0864D87602733EC86A64521F2B18177B200C"+
		"BBE117577A615D6C770988C0BAD946E208E24FA074E5AB3143DB5BFCE0FD108E4B82D120A93AD2CAFFFFFFFFFFFFFFFF", 16)

// homekitSelf is an accessory's half of HomeKit's pairing, the same on Wi-Fi and in
// a Thread network. It checks what a real one does, so an app that gets a step
// wrong gets no further.
type homekitSelf struct {
	t *testing.T

	mu  sync.Mutex
	id  string
	key ed25519.PrivateKey
	// owner is the app it is paired with, and ownerKey what that app signs with.
	owner    string
	ownerKey ed25519.PublicKey
	setup    *homekitSetup
	sent     []string
}

// homekitSetup is one pairing under way.
type homekitSetup struct {
	salt, public, secret []byte
	verifier, private    *big.Int
}

// homekitSession is an app that is opening a session or has one.
type homekitSession struct {
	theirs, ours, key []byte
	read, write       []byte
	// heard and told count the messages under each key.
	heard, told uint64
	open        bool
}

// reset makes it one that was never paired, which has another key.
func (f *homekitSelf) reset() {
	f.mu.Lock()
	defer f.mu.Unlock()
	_, key, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		f.t.Fatal(err)
	}
	f.id, f.key, f.owner, f.setup = "1A:2B:3C:4D:5E:6F", key, "", nil
}

// edit changes the accessory from the next request on.
func (f *homekitSelf) edit(change func()) {
	f.mu.Lock()
	defer f.mu.Unlock()
	change()
}

// wantSent holds what it was set to since the last look to these.
func (f *homekitSelf) wantSent(t *testing.T, want ...string) {
	t.Helper()
	f.mu.Lock()
	defer f.mu.Unlock()
	if !slices.Equal(f.sent, want) {
		t.Fatalf("the accessory was set %q, want %q", f.sent, want)
	}
	f.sent = nil
}

// ---- what a message carries ----------------------------------------------------------

// tlv is one item of a message, a long value in pieces.
func tlv(kind byte, value []byte) []byte {
	var out []byte
	for {
		piece := value[:min(len(value), 255)]
		out = append(append(out, kind, byte(len(piece))), piece...)
		if value = value[len(piece):]; len(value) == 0 {
			return out
		}
	}
}

func tlvItems(said []byte) map[byte][]byte {
	out := map[byte][]byte{}
	for len(said) >= 2 {
		size := int(said[1])
		out[said[0]] = append(out[said[0]], said[2:2+size]...)
		said = said[2+size:]
	}
	return out
}

// tlvList is a list as HomeKit writes one: its items with an empty one between
// them.
func tlvList(kind, item byte, items [][]byte) []byte {
	var out [][]byte
	for _, one := range items {
		out = append(out, tlv(item, one))
	}
	return tlv(kind, bytes.Join(out, []byte{0, 0}))
}

func (f *homekitSelf) derive(secret []byte, name, use string) []byte {
	key, err := hkdf.Key(sha512.New, secret, []byte(name+"-Salt"), name+"-"+use, 32)
	if err != nil {
		f.t.Error(err)
	}
	return key
}

func (f *homekitSelf) seal(key []byte, label string, said, beside []byte) []byte {
	box, err := chacha20poly1305.New(key)
	if err != nil {
		f.t.Error(err)
		return nil
	}
	return box.Seal(nil, []byte("\x00\x00\x00\x00"+label), said, beside)
}

func (f *homekitSelf) unseal(key []byte, label string, said, beside []byte) []byte {
	box, err := chacha20poly1305.New(key)
	if err != nil {
		f.t.Error(err)
		return nil
	}
	out, err := box.Open(nil, []byte("\x00\x00\x00\x00"+label), said, beside)
	if err != nil {
		f.t.Errorf("%q does not open: %v", label, err)
	}
	return out
}

// turn is the label of the n-th message under one key, which it counts.
func turn(n *uint64) string {
	*n++
	return string(binary.LittleEndian.AppendUint64(nil, *n-1))
}

// ---- pairing -------------------------------------------------------------------------

func digest(parts ...[]byte) []byte {
	sum := sha512.Sum512(bytes.Join(parts, nil))
	return sum[:]
}

func wide(n *big.Int) []byte { return n.FillBytes(make([]byte, 384)) }

func homekitRefusal(state, reason byte) []byte {
	return append(tlv(6, []byte{state}), tlv(7, []byte{reason})...)
}

// pair is pair setup, HomeKit's six messages with a code (SRP-6a).
func (f *homekitSelf) pair(said map[byte][]byte) []byte {
	state := byte(0)
	if len(said[6]) == 1 {
		state = said[6][0]
	}
	if state != 1 && f.setup == nil {
		return homekitRefusal(state+1, 1)
	}
	g, s := big.NewInt(5), f.setup
	switch state {
	case 1:
		if f.owner != "" {
			return homekitRefusal(2, 6)
		}
		if !bytes.Equal(said[0], []byte{0}) {
			f.t.Errorf("the pairing method is %v, want 0", said[0])
		}
		s = &homekitSetup{salt: make([]byte, 16)}
		private := make([]byte, 32)
		_, _ = rand.Read(s.salt)
		_, _ = rand.Read(private)
		x := new(big.Int).SetBytes(digest(s.salt, digest([]byte("Pair-Setup:"+homekitCode))))
		k := new(big.Int).SetBytes(digest(wide(srpPrime), wide(g)))
		s.verifier, s.private = new(big.Int).Exp(g, x, srpPrime), new(big.Int).SetBytes(private)
		public := new(big.Int).Mul(k, s.verifier)
		public.Add(public, new(big.Int).Exp(g, s.private, srpPrime))
		s.public, f.setup = wide(public.Mod(public, srpPrime)), s
		return slices.Concat(tlv(6, []byte{2}), tlv(3, s.public), tlv(2, s.salt))
	case 3:
		mixed := new(big.Int).SetBytes(digest(said[3], s.public))
		shared := new(big.Int).Exp(s.verifier, mixed, srpPrime)
		shared.Mul(shared, new(big.Int).SetBytes(said[3]))
		s.secret = digest(wide(shared.Exp(shared, s.private, srpPrime)))
		group := digest(wide(srpPrime))
		for i, b := range digest([]byte{5}) {
			group[i] ^= b
		}
		if !bytes.Equal(said[4], digest(group, digest([]byte("Pair-Setup")), s.salt, said[3], s.public, s.secret)) {
			f.setup = nil
			return homekitRefusal(4, 2)
		}
		return append(tlv(6, []byte{4}), tlv(4, digest(said[3], said[4], s.secret))...)
	case 5:
		key := f.derive(s.secret, "Pair-Setup-Encrypt", "Info")
		theirs := tlvItems(f.unseal(key, "PS-Msg05", said[5], nil))
		signed := slices.Concat(f.derive(s.secret, "Pair-Setup-Controller-Sign", "Info"), theirs[1], theirs[3])
		if !ed25519.Verify(theirs[3], signed, theirs[10]) {
			f.t.Error("the app's signature is not its own")
			return homekitRefusal(6, 2)
		}
		f.owner, f.ownerKey, f.setup = string(theirs[1]), theirs[3], nil
		public := f.key.Public().(ed25519.PublicKey)
		signature := ed25519.Sign(f.key, slices.Concat(
			f.derive(s.secret, "Pair-Setup-Accessory-Sign", "Info"), []byte(f.id), public))
		said := slices.Concat(tlv(1, []byte(f.id)), tlv(3, public), tlv(10, signature))
		return append(tlv(6, []byte{6}), tlv(5, f.seal(key, "PS-Msg06", said, nil))...)
	}
	return homekitRefusal(state+1, 1)
}

// verify is pair verify, which opens a session with the app it is paired with.
func (f *homekitSelf) verify(s *homekitSession, said map[byte][]byte) []byte {
	if len(said[6]) == 1 && said[6][0] == 1 {
		once, err := ecdh.X25519().GenerateKey(rand.Reader)
		if err != nil {
			f.t.Fatal(err)
		}
		theirs, err := ecdh.X25519().NewPublicKey(said[3])
		if err != nil {
			f.t.Error(err)
			return homekitRefusal(2, 2)
		}
		shared, err := once.ECDH(theirs)
		if err != nil {
			f.t.Error(err)
			return homekitRefusal(2, 2)
		}
		*s = homekitSession{
			theirs: said[3], ours: once.PublicKey().Bytes(), key: f.derive(shared, "Pair-Verify-Encrypt", "Info"),
			read: f.derive(shared, "Control", "Read-Encryption-Key"), write: f.derive(shared, "Control", "Write-Encryption-Key"),
		}
		signature := ed25519.Sign(f.key, slices.Concat(s.ours, []byte(f.id), s.theirs))
		proof := f.seal(s.key, "PV-Msg02", append(tlv(1, []byte(f.id)), tlv(10, signature)...), nil)
		return slices.Concat(tlv(6, []byte{2}), tlv(3, s.ours), tlv(5, proof))
	}
	if s.key == nil {
		return homekitRefusal(4, 2)
	}
	proof := tlvItems(f.unseal(s.key, "PV-Msg03", said[5], nil))
	if f.owner == "" || string(proof[1]) != f.owner ||
		!ed25519.Verify(f.ownerKey, slices.Concat(s.theirs, []byte(f.owner), s.ours), proof[10]) {
		return homekitRefusal(4, 2)
	}
	s.open = true
	return tlv(6, []byte{4})
}

// pairings is where an app says which of its pairings end.
func (f *homekitSelf) pairings(said map[byte][]byte) []byte {
	if !bytes.Equal(said[0], []byte{4}) || string(said[1]) != f.owner {
		return homekitRefusal(2, 1)
	}
	f.owner = ""
	return tlv(6, []byte{2})
}

// ---- a bridge on Wi-Fi --------------------------------------------------------------------

// homekitHas is one characteristic: its type, its format, what may be done with it
// beside being read (`w` to set it, `t` to set it in time alone, `-` for one that is
// only set), its value, and its bounds.
type homekitHas struct {
	kind, format, may string
	value             any
	bounds            map[string]any
}

// homekitPart is one service of an accessory, a lamp or a sensor.
type homekitPart struct {
	kind string
	has  []homekitHas
}

// homekitBridge is a bridge on a loopback TCP port with things of many sorts behind
// it. It speaks HTTP, in sealed frames once a session is open.
type homekitBridge struct {
	homekitSelf
	at      int
	listens net.Listener
	// things is what is behind it, by each one's number, and away the status it
	// says for one that gives it no answer, or for one characteristic of it ("8 10").
	things map[int][]homekitPart
	away   map[string]int
	// fails is the path it answers with HTTP 500, and hangsUp whether it does once it
	// has taken an app.
	fails   string
	hangsUp bool
}

func newHomekitBridge(t *testing.T) *homekitBridge {
	t.Helper()
	about := func(name, model string) homekitPart {
		return homekitPart{"3E", []homekitHas{
			{"14", "bool", "-", nil, nil},
			{"20", "string", "", "Example Makers", nil},
			{"21", "string", "", model, nil},
			{"23", "string", "", name, nil},
			{"52", "string", "", "4.5.6", nil},
		}}
	}
	battery := func(left int) homekitPart {
		return homekitPart{"96", []homekitHas{{"68", "uint8", "", left, nil}, {"79", "uint8", "", 0, nil}}}
	}
	from := func(least, most, step float64) map[string]any {
		return map[string]any{"minValue": least, "maxValue": most, "minStep": step}
	}
	f := &homekitBridge{homekitSelf: homekitSelf{t: t}, away: map[string]int{}, things: map[int][]homekitPart{
		1: {about("Hall bridge", "EX-BRIDGE")},
		2: {about("Reading lamp", "EX-BULB"), {"43", []homekitHas{
			{"25", "bool", "w", true, nil},
			{"8", "int", "w", 40, from(0, 100, 1)},
			{"13", "float", "w", 30.0, from(0, 360, 1)},
			{"2F", "float", "w", 80.0, from(0, 100, 1)},
			{"CE", "uint32", "w", 370, from(153, 500, 1)},
		}}},
		3: {about("Kettle", "EX-PLUG"), {"47", []homekitHas{
			{"25", "bool", "w", true, nil},
			{"26", "bool", "", true, nil},
			{"E863F10D-079E-48FF-8F27-9C2605A29F52", "float", "", 1840.256, nil},
			{"E863F10C-079E-48FF-8F27-9C2605A29F52", "float", "", 12.5, nil},
		}}},
		4: {about("Shade", "EX-BLIND"), {"8C", []homekitHas{
			{"6D", "uint8", "", 100, from(0, 100, 1)},
			{"7C", "uint8", "w", 100, from(0, 100, 1)},
			{"72", "uint8", "", 2, nil},
		}}, battery(81)},
		5: {about("Radiator", "EX-VALVE"), {"4A", []homekitHas{
			{"F", "uint8", "", 1, nil},
			{"33", "uint8", "w", 1, map[string]any{"minValue": 0, "maxValue": 3, "minStep": 1, "valid-values": []any{0, 1}}},
			{"11", "float", "", 20.4, from(0, 100, 0.1)},
			{"35", "float", "w", 21.0, from(5, 30, 0.5)},
			{"36", "uint8", "w", 0, nil},
		}}},
		6: {about("Front door", "EX-LOCK"), {"45", []homekitHas{
			{"1D", "uint8", "", 1, nil}, {"1E", "uint8", "t", 1, nil},
		}}},
		7: {about("Garage", "EX-DOOR"), {"41", []homekitHas{
			{"E", "uint8", "", 1, nil}, {"32", "uint8", "w", 1, nil}, {"24", "bool", "", false, nil},
		}}},
		8: {
			about("Landing", "EX-SENSE"),
			{"8A", []homekitHas{{"11", "float", "", 19.26, nil}}},
			{"82", []homekitHas{{"10", "float", "", 48.0, nil}}},
			{"85", []homekitHas{{"22", "bool", "", true, nil}}},
			{"84", []homekitHas{{"6B", "float", "", 120.5, nil}}},
			battery(9),
		},
		9: {
			about("Ceiling fan", "EX-FAN"),
			{"B7", []homekitHas{
				{"23", "string", "", "Fan", nil},
				{"B0", "uint8", "w", 1, nil},
				{"BF", "uint8", "w", 1, nil},
				{"29", "float", "w", 50.0, from(0, 100, 25)},
				{"28", "int", "w", 0, nil},
			}},
			{"43", []homekitHas{
				{"23", "string", "", "Light", nil}, {"25", "bool", "w", false, nil}, {"8", "int", "w", 100, from(0, 100, 1)},
			}},
		},
		10: {about("Attic window", "EX-ENTRY"), {"80", []homekitHas{{"6A", "uint8", "", 1, nil}}}, battery(64)},
		11: {about("Remote", "EX-REMOTE"), {"89", []homekitHas{{"73", "uint8", "", nil, nil}}}, battery(70)},
	}}
	f.reset()
	f.plug()
	t.Cleanup(f.unplug)
	return f
}

// plug has it answer, at the port it had before.
func (f *homekitBridge) plug() {
	listens, err := net.Listen("tcp", "127.0.0.1:"+strconv.Itoa(f.at))
	if err != nil {
		f.t.Fatal(err)
	}
	f.listens, f.at = listens, listens.Addr().(*net.TCPAddr).Port
	go func() {
		for {
			conn, err := listens.Accept()
			if err != nil {
				return
			}
			go f.serve(conn)
		}
	}()
}

func (f *homekitBridge) unplug() { _ = f.listens.Close() }

// the is one characteristic by its accessory's number and its type.
func (f *homekitBridge) the(thing int, kind string) *homekitHas {
	for _, part := range f.things[thing] {
		for i := range part.has {
			if part.has[i].kind == kind {
				return &part.has[i]
			}
		}
	}
	f.t.Fatalf("the accessory %d has no %s", thing, kind)
	return nil
}

// numbered goes through what an accessory has, with the number of each: a service,
// then each of its characteristics, and on to the next.
func (f *homekitBridge) numbered(thing int, each func(service, id int, part homekitPart, has *homekitHas)) {
	id := 0
	for _, part := range f.things[thing] {
		id++
		service := id
		for i := range part.has {
			id++
			each(service, id, part, &part.has[i])
		}
	}
}

func (f *homekitBridge) serve(conn net.Conn) {
	defer func() { _ = conn.Close() }()
	s := &homekitSession{}
	in := bufio.NewReader(&homekitFrames{f, conn, s})
	for {
		req, err := http.ReadRequest(in)
		if err != nil {
			return
		}
		body, err := io.ReadAll(req.Body)
		if err != nil {
			return
		}
		sealed := s.open
		f.mu.Lock()
		status, sort, said := f.answer(s, req, body)
		gone := f.hangsUp && f.owner != ""
		f.mu.Unlock()
		if gone {
			return
		}
		out := fmt.Appendf(nil, "HTTP/1.1 %d %s\r\n", status, http.StatusText(status))
		switch {
		case status == http.StatusNoContent:
			out = append(out, "\r\n"...)
		case req.URL.Path == "/accessories":
			// A long one goes out in chunks, as some send it.
			out = fmt.Appendf(out, "Content-Type: %s\r\nTransfer-Encoding: chunked\r\n\r\n", sort)
			for piece := range slices.Chunk(said, 700) {
				out = fmt.Appendf(out, "%x\r\n%s\r\n", len(piece), piece)
			}
			out = append(out, "0\r\n\r\n"...)
		default:
			out = append(fmt.Appendf(out, "Content-Type: %s\r\nContent-Length: %d\r\n\r\n", sort, len(said)), said...)
		}
		if sealed {
			var frames []byte
			for piece := range slices.Chunk(out, 1024) {
				size := binary.LittleEndian.AppendUint16(nil, uint16(len(piece)))
				frames = append(append(frames, size...), f.seal(s.read, turn(&s.told), piece, size)...)
			}
			out = frames
		}
		if _, err := conn.Write(out); err != nil {
			return
		}
	}
}

// homekitFrames is what an app says on one connection, opened once it is sealed.
type homekitFrames struct {
	*homekitBridge
	conn net.Conn
	*homekitSession
}

func (r *homekitFrames) Read(out []byte) (int, error) {
	if !r.homekitSession.open {
		return r.conn.Read(out)
	}
	size := make([]byte, 2)
	if _, err := io.ReadFull(r.conn, size); err != nil {
		return 0, err
	}
	frame := make([]byte, int(binary.LittleEndian.Uint16(size))+chacha20poly1305.Overhead)
	if _, err := io.ReadFull(r.conn, frame); err != nil {
		return 0, err
	}
	said := r.unseal(r.write, turn(&r.heard), frame, size)
	if len(said) == 0 || len(said) > min(len(out), 1024) {
		return 0, fmt.Errorf("a frame of %d bytes", len(said))
	}
	return copy(out, said), nil
}

func (f *homekitBridge) answer(s *homekitSession, req *http.Request, body []byte) (status int, sort string, said []byte) {
	const items, objects = "application/pairing+tlv8", "application/hap+json"
	if req.Host == "" {
		f.t.Errorf("%s %s names no host", req.Method, req.URL)
	}
	what := req.Method + " " + req.URL.Path
	if req.URL.Path == f.fails {
		return http.StatusInternalServerError, objects, []byte(`{"status":-70402}`)
	}
	switch what {
	case "POST /pair-setup", "POST /pair-verify":
		if got := req.Header.Get("Content-Type"); got != items {
			f.t.Errorf("%s has the content type %q", what, got)
		}
		if what == "POST /pair-setup" {
			return http.StatusOK, items, f.pair(tlvItems(body))
		}
		return http.StatusOK, items, f.verify(s, tlvItems(body))
	}
	if !s.open {
		return 470, objects, []byte(`{"status":-70401}`)
	}
	var out any
	switch what {
	case "POST /pairings":
		return http.StatusOK, items, f.pairings(tlvItems(body))
	case "GET /accessories":
		out = f.database()
	case "GET /characteristics":
		status, out = f.tells(strings.Split(req.URL.Query().Get("id"), ","))
	case "PUT /characteristics":
		if status, out = f.takes(body); status == http.StatusNoContent {
			return status, "", nil
		}
	default:
		return http.StatusNotFound, objects, []byte(`{"status":-70409}`)
	}
	said, err := json.Marshal(out)
	if err != nil {
		f.t.Error(err)
	}
	return max(status, http.StatusOK), objects, said
}

// database is everything there is, as HomeKit lists it. Apple's own types may be
// written short or whole, so every other accessory's are whole.
func (f *homekitBridge) database() any {
	var out []any
	for _, aid := range slices.Sorted(maps.Keys(f.things)) {
		spelled := func(kind string) string {
			if len(kind) > 8 || aid%2 == 0 {
				return kind
			}
			return strings.Repeat("0", 8-len(kind)) + kind + "-0000-1000-8000-0026BB765291"
		}
		services := map[int]map[string]any{}
		f.numbered(aid, func(service, id int, part homekitPart, has *homekitHas) {
			if services[service] == nil {
				services[service] = map[string]any{"iid": service, "type": spelled(part.kind), "primary": part.kind == "B7", "characteristics": []any{}}
			}
			perms := map[string][]string{"": {"pr", "ev"}, "w": {"pr", "pw", "ev"}, "t": {"pr", "pw", "ev", "tw"}, "-": {"pw"}}[has.may]
			about := map[string]any{"iid": id, "type": spelled(has.kind), "format": has.format, "perms": perms}
			maps.Copy(about, has.bounds)
			if has.may != "-" {
				about["value"] = has.value
			}
			services[service]["characteristics"] = append(services[service]["characteristics"].([]any), about)
		})
		var listed []any
		for _, id := range slices.Sorted(maps.Keys(services)) {
			listed = append(listed, services[id])
		}
		out = append(out, map[string]any{"aid": aid, "services": listed})
	}
	return map[string]any{"accessories": out}
}

// find is the characteristic an app names by two numbers, nil for none.
func (f *homekitBridge) find(aid, iid int) (found *homekitHas) {
	f.numbered(aid, func(_, id int, _ homekitPart, has *homekitHas) {
		if id == iid {
			found = has
		}
	})
	return found
}

// unanswered is the status of a characteristic that gives no answer, 0 for one that
// does.
func (f *homekitBridge) unanswered(aid int, has *homekitHas) int {
	return cmp.Or(f.away[strconv.Itoa(aid)], f.away[fmt.Sprintf("%d %s", aid, has.kind)])
}

// tells is what some characteristics say, with a status on each where one of them
// did not.
func (f *homekitBridge) tells(ids []string) (int, any) {
	if len(ids) > 50 {
		f.t.Errorf("%d characteristics are asked for at once", len(ids))
	}
	status, out := http.StatusOK, []map[string]any{}
	for _, id := range ids {
		var aid, iid int
		if _, err := fmt.Sscanf(id, "%d.%d", &aid, &iid); err != nil {
			f.t.Errorf("a characteristic is asked for as %q", id)
			return http.StatusBadRequest, map[string]any{"status": -70410}
		}
		one := map[string]any{"aid": aid, "iid": iid}
		switch has := f.find(aid, iid); {
		case has == nil || has.may == "-":
			f.t.Errorf("%s is asked for, which there is none of to read", id)
			one["status"] = -70409
		case f.unanswered(aid, has) != 0:
			one["status"] = f.unanswered(aid, has)
		default:
			one["value"] = has.value
		}
		if one["status"] != nil {
			status = http.StatusMultiStatus
		}
		out = append(out, one)
	}
	if status != http.StatusOK {
		for _, one := range out {
			if one["status"] == nil {
				one["status"] = 0
			}
		}
	}
	return status, map[string]any{"characteristics": out}
}

// takes sets some characteristics, and says nothing where it could set them all.
func (f *homekitBridge) takes(body []byte) (int, any) {
	var asked struct {
		Characteristics []struct {
			Aid, Iid int
			Value    any
		}
	}
	if err := json.Unmarshal(body, &asked); err != nil {
		f.t.Errorf("a write is %s: %v", body, err)
		return http.StatusBadRequest, map[string]any{"status": -70410}
	}
	status, out := http.StatusNoContent, []any{}
	for _, one := range asked.Characteristics {
		code := 0
		switch has := f.find(one.Aid, one.Iid); {
		case has == nil || has.may != "w":
			f.t.Errorf("%d.%d is set, which nobody may", one.Aid, one.Iid)
			code = -70404
		case f.unanswered(one.Aid, has) != 0:
			code = f.unanswered(one.Aid, has)
		case !fits(one.Value, has):
			f.t.Errorf("%s is set to %v, which it does not take", has.kind, one.Value)
			code = -70410
		default:
			has.value = one.Value
			f.sent = append(f.sent, fmt.Sprintf("%d %s %v", one.Aid, has.kind, one.Value))
			if has.kind == "7C" {
				// A blind is on its way for a while.
				f.the(one.Aid, "72").value = 1
			}
		}
		if code != 0 {
			status = http.StatusMultiStatus
		}
		out = append(out, map[string]any{"aid": one.Aid, "iid": one.Iid, "status": code})
	}
	return status, map[string]any{"characteristics": out}
}

// fits is whether a characteristic takes a value: one of its format, within its
// bounds and on one of its steps.
func fits(value any, has *homekitHas) bool {
	if has.format == "bool" {
		_, ok := value.(bool)
		return ok
	}
	n, ok := value.(float64)
	if !ok || (has.format != "float" && n != math.Trunc(n)) {
		return false
	}
	if choices, _ := has.bounds["valid-values"].([]any); choices != nil {
		return slices.ContainsFunc(choices, func(one any) bool { return fmt.Sprint(one) == fmt.Sprint(n) })
	}
	if least, ok := has.bounds["minValue"].(float64); ok {
		most, step := has.bounds["maxValue"].(float64), has.bounds["minStep"].(float64)
		return n >= least && n <= most && math.Abs(math.Remainder(n-least, step)) < 1e-6
	}
	return true
}

// ---- a purifier in a Thread network ----------------------------------------------------------

// homekitPurifier is an air purifier on a loopback UDP port. It answers in the ways a
// CoAP server may: in blocks, after an acknowledgement of its own, or not the first
// time.
type homekitPurifier struct {
	homekitSelf
	at       netip.AddrPort
	conn     *net.UDPConn
	sessions map[netip.AddrPort]*homekitSession
	// answers is what each message was answered, for one that is sent again.
	answers map[string][][]byte
	// rest is what of a long answer is still to be asked for.
	rest map[netip.AddrPort][]byte
	// lose is how many answers get lost on the way, and late whether it says
	// that it has a request before it answers it.
	lose   int
	late   bool
	number uint16
	values map[uint16][]byte
}

// purifierHas is what the purifier has: the number of each characteristic's
// service, its own, its type, its format, and what may be done with it.
var purifierHas = []struct {
	service string
	id      uint16
	kind    string
	format  byte
	rights  uint16
	step    []byte
}{
	{"3E", 2, "14", 1, 0x20, nil},
	{"3E", 3, "20", 25, 0x10, nil},
	{"3E", 4, "21", 25, 0x10, nil},
	{"3E", 5, "23", 25, 0x10, nil},
	{"3E", 6, "30", 25, 0x10, nil},
	{"3E", 7, "52", 25, 0x10, nil},
	{"55", 11, "4C", 27, 0x03, nil},
	{"55", 12, "4E", 27, 0x03, nil},
	{"55", 13, "50", 27, 0x30, nil},
	{"BB", 21, "B0", 4, 0xB0, nil},
	{"BB", 22, "A9", 4, 0x90, nil},
	{"BB", 23, "A8", 4, 0xB0, nil},
	{"BB", 24, "29", 20, 0xB0, packedFloat(20)},
	{"BB", 25, "A7", 4, 0xB0, nil},
	{"BB", 26, "00000006-5E50-11EC-B400-0A80FF2603DE", 4, 0xB0, nil},
	{"BA", 31, "AB", 20, 0x90, nil},
	{"BA", 32, "AC", 4, 0x90, nil},
	{"8D", 41, "95", 4, 0x90, nil},
	{"8D", 42, "C6", 20, 0x90, nil},
	// Its maker's clock, which nobody here knows.
	{"00000100-5E50-11EC-B400-0A80FF2603DE", 61, "00000101-5E50-11EC-B400-0A80FF2603DE", 16, 0xB0, nil},
}

func packedFloat(v float32) []byte {
	return binary.LittleEndian.AppendUint32(nil, math.Float32bits(v))
}

func newHomekitPurifier(t *testing.T) *homekitPurifier {
	t.Helper()
	f := &homekitPurifier{
		homekitSelf: homekitSelf{t: t}, sessions: map[netip.AddrPort]*homekitSession{},
		answers: map[string][][]byte{}, rest: map[netip.AddrPort][]byte{}, values: map[uint16][]byte{
			3: []byte("Example Makers"), 4: []byte("EX-PURE"), 5: []byte("Purifier 1A2B"), 6: []byte("EX4MPL3"), 7: []byte("1.2.3"),
			21: {1}, 22: {2}, 23: {1}, 24: packedFloat(40), 25: {0}, 26: {0},
			31: packedFloat(80.6), 32: {0}, 41: {2}, 42: packedFloat(12.3), 61: {0, 0, 0, 0},
		},
	}
	f.reset()
	f.plug()
	t.Cleanup(f.unplug)
	return f
}

// plug has it answer, at the port it had before.
func (f *homekitPurifier) plug() {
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

func (f *homekitPurifier) unplug() { _ = f.conn.Close() }

func (f *homekitPurifier) hear(from netip.AddrPort, said []byte) {
	if len(said) < 4 || said[0]>>6 != 1 || said[0]>>4&3 != 0 {
		// An acknowledgement of an answer of its own.
		return
	}
	number, token, at := binary.BigEndian.Uint16(said[2:]), said[4:4+said[0]&15], 4+int(said[0]&15)
	once := fmt.Sprintf("%s %d", from, number)
	if before, again := f.answers[once]; again {
		f.send(from, before)
		return
	}
	option, path, block := 0, "", -1
	for at < len(said) && said[at] != 0xFF {
		step, size := int(said[at]>>4), int(said[at]&15)
		at++
		if step == 13 {
			step, at = 13+int(said[at]), at+1
		}
		switch option += step; option {
		case 11:
			path = string(said[at : at+size])
		case 23:
			block = 0
			for _, b := range said[at : at+size] {
				block = block<<8 | int(b)
			}
		default:
			f.t.Errorf("a request has the CoAP option %d", option)
		}
		at += size
	}
	var payload []byte
	if at < len(said) {
		payload = said[at+1:]
	}

	code, body := byte(0x44), []byte(nil)
	if block > 0 {
		if body = f.rest[from]; len(payload) > 0 || block&15 != 4 {
			f.t.Errorf("block %#x was asked for with %d bytes", block, len(payload))
		}
	} else {
		code, body = f.answer(from, path, payload)
	}
	// A long answer goes out 256 bytes at a time.
	part, options := body, []byte(nil)
	if at := max(block, 0) >> 4; at > 0 || len(body) > 256 {
		part = body[min(at*256, len(body)):min((at+1)*256, len(body))]
		which := at<<4 | 4
		if f.rest[from] = body; (at+1)*256 < len(body) {
			which |= 8
		}
		options = binary.BigEndian.AppendUint16([]byte{0xD2, 10}, uint16(which))
	}
	message := func(kind byte, number uint16) []byte {
		out := binary.BigEndian.AppendUint16([]byte{0x40 | kind<<4 | byte(len(token)), code}, number)
		out = append(append(out, token...), options...)
		if len(part) > 0 {
			out = append(append(out, 0xFF), part...)
		}
		return out
	}
	answers := [][]byte{message(2, number)}
	if f.late {
		f.number++
		answers = [][]byte{binary.BigEndian.AppendUint16([]byte{0x60, 0}, number), message(0, f.number)}
	}
	f.answers[once] = answers
	if f.lose > 0 {
		f.lose--
		return
	}
	f.send(from, answers)
}

func (f *homekitPurifier) send(to netip.AddrPort, messages [][]byte) {
	for _, message := range messages {
		_, _ = f.conn.WriteToUDPAddrPort(message, to)
	}
}

func (f *homekitPurifier) answer(from netip.AddrPort, path string, payload []byte) (code byte, body []byte) {
	s := f.sessions[from]
	switch path {
	case "1":
		return 0x44, f.pair(tlvItems(payload))
	case "2":
		if s == nil {
			s = &homekitSession{}
			f.sessions[from] = s
		}
		return 0x44, f.verify(s, tlvItems(payload))
	case "":
		if s != nil && s.open {
			return 0x44, f.serve(s, payload)
		}
	}
	return 0x84, nil
}

// serve answers the requests of one message, each after the other. A question and
// its answer have one number.
func (f *homekitPurifier) serve(s *homekitSession, payload []byte) []byte {
	label := turn(&s.heard)
	var out []byte
	for said := f.unseal(s.write, label, payload, nil); len(said) >= 7; {
		what, tid, id, size := said[1], said[2], binary.LittleEndian.Uint16(said[3:]), int(binary.LittleEndian.Uint16(said[5:]))
		status, body := f.do(what, id, said[7:7+size])
		out = append(out, 0x02, tid, status)
		out = append(binary.LittleEndian.AppendUint16(out, uint16(len(body))), body...)
		said = said[7+size:]
	}
	return f.seal(s.read, label, out, nil)
}

func (f *homekitPurifier) do(what byte, id uint16, body []byte) (status byte, answer []byte) {
	if what == 9 {
		return 0, purifierDatabase()
	}
	if value := f.values[id]; what == 3 && value != nil && len(body) == 0 {
		return 0, tlv(1, value)
	}
	for _, one := range purifierHas {
		if one.id != id {
			continue
		}
		if what != 2 || one.rights&0x20 == 0 {
			return 6, nil
		}
		value := tlvItems(body)[1]
		switch id {
		case 13:
			return 0, tlv(1, f.pairings(tlvItems(value)))
		case 21:
			f.values[22] = []byte{value[0] * 2}
		case 24:
			if speed := math.Float32frombits(binary.LittleEndian.Uint32(value)); speed < 0 || speed > 100 || math.Mod(float64(speed), 20) != 0 {
				f.t.Errorf("the speed was set to %v, which it does not take", speed)
				return 6, nil
			}
		}
		f.values[id] = value
		f.sent = append(f.sent, one.kind+" "+hex.EncodeToString(value))
		return 0, nil
	}
	return 4, nil
}

// purifierDatabase is everything it has, as HomeKit lists it: the accessory, its
// services and their characteristics.
func purifierDatabase() []byte {
	whole := func(kind string) []byte {
		if len(kind) <= 8 {
			kind = strings.Repeat("0", 8-len(kind)) + kind + "-0000-1000-8000-0026BB765291"
		}
		uuid, _ := hex.DecodeString(strings.ReplaceAll(kind, "-", ""))
		slices.Reverse(uuid)
		return uuid
	}
	u16 := func(n uint16) []byte { return binary.LittleEndian.AppendUint16(nil, n) }
	var order []string
	held := map[string][][]byte{}
	for _, one := range purifierHas {
		if held[one.service] == nil {
			order = append(order, one.service)
		}
		about := slices.Concat(tlv(4, whole(one.kind)), tlv(5, u16(one.id)), tlv(10, u16(one.rights)),
			tlv(12, []byte{one.format, 0, 0xAD, 0x27, 1, 0, 0}))
		if one.step != nil {
			about = slices.Concat(about, tlv(13, append(packedFloat(0), packedFloat(100)...)), tlv(14, one.step))
		}
		held[one.service] = append(held[one.service], about)
	}
	var services [][]byte
	for i, service := range order {
		about := slices.Concat(tlv(6, whole(service)), tlv(7, u16(uint16(i*10+1))))
		if service == "BB" {
			about = append(about, tlv(15, []byte{1, 0})...)
		}
		services = append(services, append(about, tlvList(0x14, 0x13, held[service])...))
	}
	return tlvList(0x18, 0x19, [][]byte{append(tlv(0x1A, u16(1)), tlvList(0x16, 0x15, services)...)})
}
