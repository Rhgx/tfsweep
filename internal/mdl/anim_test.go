package mdl

import (
	"encoding/binary"
	"math"
	"testing"
)

func near(a, b float32) bool { return math.Abs(float64(a-b)) < 1e-4 }

func nearQuat(a, b Quat) bool {
	for k := range a {
		if !near(a[k], b[k]) {
			return false
		}
	}
	return true
}

func TestHalfFloat(t *testing.T) {
	for _, c := range []struct {
		bits uint16
		want float32
	}{
		{0x0000, 0},
		{0x3c00, 1},
		{0xc000, -2},
		{0x3555, 0.33325195},
		{0x0001, 1.0 / (1 << 24)}, // smallest subnormal
		{0x7bff, 65504},
	} {
		if got := halfFloat(c.bits); got != c.want {
			t.Errorf("halfFloat(%#04x) = %v, want %v", c.bits, got, c.want)
		}
	}
}

func TestPackedQuaternions(t *testing.T) {
	// Quaternion48: x and y at 32768 and z at 16384 are 0, leaving w = ±1.
	q48 := make([]byte, 6)
	binary.LittleEndian.PutUint16(q48, 32768)
	binary.LittleEndian.PutUint16(q48[2:], 32768)
	binary.LittleEndian.PutUint16(q48[4:], 16384)
	if got := quat48(q48); !nearQuat(got, Quat{0, 0, 0, 1}) {
		t.Errorf("quat48 identity = %v", got)
	}
	binary.LittleEndian.PutUint16(q48[4:], 16384|0x8000)
	if got := quat48(q48); !nearQuat(got, Quat{0, 0, 0, -1}) {
		t.Errorf("quat48 negative w = %v", got)
	}
	// x = 0.5: 32768 + 16384.
	binary.LittleEndian.PutUint16(q48, 49152)
	binary.LittleEndian.PutUint16(q48[4:], 16384)
	if got := quat48(q48); !nearQuat(got, Quat{0.5, 0, 0, float32(math.Sqrt(0.75))}) {
		t.Errorf("quat48 x 0.5 = %v", got)
	}

	// Quaternion64: 21 bits each, centred on 1048576.
	const mid = 1048576
	q64 := make([]byte, 8)
	binary.LittleEndian.PutUint64(q64, mid|mid<<21|mid<<42)
	if got := quat64(q64); !nearQuat(got, Quat{0, 0, 0, 1}) {
		t.Errorf("quat64 identity = %v", got)
	}
}

func TestAngleQuaternion(t *testing.T) {
	half := float32(math.Sqrt(0.5))
	for _, c := range []struct {
		angle [3]float32
		want  Quat
	}{
		{[3]float32{0, 0, 0}, Quat{0, 0, 0, 1}},
		{[3]float32{math.Pi / 2, 0, 0}, Quat{half, 0, 0, half}}, // roll about x
		{[3]float32{0, math.Pi / 2, 0}, Quat{0, half, 0, half}}, // pitch about y
		{[3]float32{0, 0, math.Pi / 2}, Quat{0, 0, half, half}}, // yaw about z
	} {
		if got := AngleQuaternion(c.angle); !nearQuat(got, c.want) {
			t.Errorf("AngleQuaternion(%v) = %v, want %v", c.angle, got, c.want)
		}
	}
}

func TestQuaternionAlign(t *testing.T) {
	p := Quat{0, 0, 0, 1}
	if got := quaternionAlign(p, Quat{0, 0, 0, -1}); got != (Quat{0, 0, 0, 1}) {
		t.Errorf("flipped: %v", got)
	}
	if got := quaternionAlign(p, Quat{0.6, 0, 0, 0.8}); got != (Quat{0.6, 0, 0, 0.8}) {
		t.Errorf("kept: %v", got)
	}
}
