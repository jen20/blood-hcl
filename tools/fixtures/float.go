package main

import "math"

// The functions in this file are math.Log, math.Exp and math.Pow of Go, from the
// files log.go, exp.go and pow.go of the package math, without the assembly that
// some processors use. The language lets the compiler join a multiplication and an
// addition to one step, which rounds in another way, except if a conversion to
// float64 is around the product. So each such product has one, and the results are
// the same on every machine.
//
// The method and the constants of portableLog and portableExp are from FreeBSD.
// NOTICE has the notices for them.

const (
	ln2High = 6.93147180369123816490e-01
	ln2Low  = 1.90821492927058770002e-10
)

func portableLog(x float64) float64 {
	const (
		l1 = 6.666666666666735130e-01
		l2 = 3.999999999940941908e-01
		l3 = 2.857142874366239149e-01
		l4 = 2.222219843214978396e-01
		l5 = 1.818357216161805012e-01
		l6 = 1.531383769920937332e-01
		l7 = 1.479819860511658591e-01
	)
	switch {
	case math.IsNaN(x) || math.IsInf(x, 1):
		return x
	case x < 0:
		return math.NaN()
	case x == 0:
		return math.Inf(-1)
	}
	f1, ki := math.Frexp(x)
	if f1 < math.Sqrt2/2 {
		f1 *= 2
		ki--
	}
	f := f1 - 1
	k := float64(ki)

	s := f / (2 + f)
	s2 := float64(s * s)
	s4 := float64(s2 * s2)
	t1 := float64(s2 * (l1 + float64(s4*(l3+float64(s4*(l5+float64(s4*l7)))))))
	t2 := float64(s4 * (l2 + float64(s4*(l4+float64(s4*l6)))))
	r := t1 + t2
	half := float64(float64(0.5*f) * f)
	return float64(k*ln2High) - ((half - (float64(s*(half+r)) + float64(k*ln2Low))) - f)
}

func portableExp(x float64) float64 {
	const (
		log2e     = 1.44269504088896338700e+00
		overflow  = 7.09782712893383973096e+02
		underflow = -7.45133219101941108420e+02
		nearZero  = 1.0 / (1 << 28)

		p1 = 1.66666666666666657415e-01
		p2 = -2.77777777770155933842e-03
		p3 = 6.61375632143793436117e-05
		p4 = -1.65339022054652515390e-06
		p5 = 4.13813679705723846039e-08
	)
	switch {
	case math.IsNaN(x):
		return x
	case x > overflow:
		return math.Inf(1)
	case x < underflow:
		return 0
	case -nearZero < x && x < nearZero:
		return 1 + x
	}
	var k int
	switch {
	case x < 0:
		k = int(float64(log2e*x) - 0.5)
	case x > 0:
		k = int(float64(log2e*x) + 0.5)
	}
	high := x - float64(float64(k)*ln2High)
	low := float64(float64(k) * ln2Low)

	r := high - low
	t := float64(r * r)
	c := r - float64(t*(p1+float64(t*(p2+float64(t*(p3+float64(t*(p4+float64(t*p5)))))))))
	y := 1 - ((low - float64(r*c)/(2-c)) - high)
	return math.Ldexp(y, k)
}

func portablePow(x, y float64) float64 {
	whole, rest := math.Modf(math.Abs(y))
	if x == 0 || x == 1 || y == 0 || math.IsNaN(x) || math.IsNaN(y) || math.IsInf(x, 0) || math.IsInf(y, 0) ||
		math.Abs(y) == 0.5 || rest != 0 && x < 0 || whole >= 1<<63 {
		// The result of these cases needs no calculation that rounds, apart from a
		// square root and a division, which are the same on every machine.
		return math.Pow(x, y)
	}

	// The result is a * 2^exp.
	a := 1.0
	exp := 0
	if rest != 0 {
		if rest > 0.5 {
			rest--
			whole++
		}
		a = portableExp(float64(rest * portableLog(x)))
	}
	x1, xe := math.Frexp(x)
	for i := int64(whole); i != 0; i >>= 1 {
		if xe < -1<<12 || 1<<12 < xe {
			exp += xe
			break
		}
		if i&1 == 1 {
			a = float64(a * x1)
			exp += xe
		}
		x1 = float64(x1 * x1)
		xe <<= 1
		if x1 < .5 {
			x1 += x1
			xe--
		}
	}
	if y < 0 {
		a = 1 / a
		exp = -exp
	}
	return math.Ldexp(a, exp)
}
