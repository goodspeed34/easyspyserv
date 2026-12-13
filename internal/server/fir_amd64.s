//go:build !purego

#include "textflag.h"
#include "go_asm.h"

// AVX requires both CPU support and an OS that saves XMM and YMM state.
TEXT ·hasAVX(SB), NOSPLIT, $0-1
 MOVB $0, ret+0(FP)
 MOVL $1, AX
 CPUID
 ANDL $0x18000000, CX
 CMPL CX, $0x18000000
 JNE noAVX
 XORL CX, CX
 XGETBV
 ANDL $6, AX
 CMPL AX, $6
 JNE noAVX
 MOVB $1, ret+0(FP)
noAVX:
 RET

DATA ·half<>+0(SB)/8, $0.5
GLOBL ·half<>(SB), RODATA|NOPTR, $8

// Two adjacent complex outputs per YMM register. Preserve scalar order:
// start with the center tap, then add one symmetric pair at a time.
#define CENTER(off, acc) \
 VMULPD off(SI), Y8, acc
#define PAIR(off, acc, tmp) \
 VMOVUPD off(AX), tmp; \
 VADDPD off(BX), tmp, tmp; \
 VMULPD Y8, tmp, tmp; \
 VADDPD tmp, acc, acc

TEXT ·downVector(SB), NOSPLIT, $0-32
 MOVQ dst+0(FP), DI
 MOVQ even+8(FP), SI
 MOVQ odd+16(FP), DX
 MOVQ n+24(FP), CX
block:
 VBROADCASTSD ·half<>(SB), Y8
 CENTER(0,Y0)
 CENTER(32,Y1)
 CENTER(64,Y2)
 CENTER(96,Y3)
 CENTER(128,Y4)
 CENTER(160,Y5)
 CENTER(192,Y6)
 CENTER(224,Y7)
 MOVQ DX, AX
 LEAQ 496(DX), BX
 LEAQ ·taps(SB), R8
pair:
 VBROADCASTSD (R8), Y8
 PAIR(0,Y0,Y9)
 PAIR(32,Y1,Y10)
 PAIR(64,Y2,Y11)
 PAIR(96,Y3,Y12)
 PAIR(128,Y4,Y9)
 PAIR(160,Y5,Y10)
 PAIR(192,Y6,Y11)
 PAIR(224,Y7,Y12)
 ADDQ $8, R8
 ADDQ $16, AX
 SUBQ $16, BX
 CMPQ AX, BX
 JB pair
 VMOVUPD Y0, 0(DI)
 VMOVUPD Y1, 32(DI)
 VMOVUPD Y2, 64(DI)
 VMOVUPD Y3, 96(DI)
 VMOVUPD Y4, 128(DI)
 VMOVUPD Y5, 160(DI)
 VMOVUPD Y6, 192(DI)
 VMOVUPD Y7, 224(DI)
 ADDQ $256, DI
 ADDQ $256, SI
 ADDQ $256, DX
 SUBQ $16, CX
 JNZ block
 VZEROUPPER
 RET

// Each XMM accumulator holds both I and Q of one fractional-delay phase.
// Reuse the sample load across phases without changing addition order.
#define PHASE(ptr, acc, tmp) \
 VMOVDDUP (ptr)(AX*8), tmp; \
 VMULPD X7, tmp, tmp; \
 VADDPD tmp, acc, acc
#define FIRST3 \
 VMOVUPD (SI), X7; \
 PHASE(R8,X0,X8); \
 PHASE(R9,X1,X9); \
 PHASE(R10,X2,X10)
#define NEXT(label) \
 ADDQ $16, SI; \
 INCQ AX; \
 CMPQ AX, $const_sincTaps; \
 JB label

TEXT ·audioVector(SB), NOSPLIT, $0-32
 MOVQ x+0(FP), SI
 MOVQ h+8(FP), BX
 MOVQ y+16(FP), DI
 MOVQ n+24(FP), CX
 MOVQ (BX), R8
 MOVQ 8(BX), R9
 MOVQ 16(BX), R10
 MOVQ 24(BX), R11
 MOVQ 32(BX), R12
 MOVQ 40(BX), R13
 XORQ AX, AX
 VXORPD X0, X0, X0
 VXORPD X1, X1, X1
 VXORPD X2, X2, X2
 VXORPD X3, X3, X3
 VXORPD X4, X4, X4
 VXORPD X5, X5, X5
 CMPQ CX, $3
 JE three
 CMPQ CX, $4
 JE four
 CMPQ CX, $5
 JE five
six:
 FIRST3
 PHASE(R11,X3,X11)
 PHASE(R12,X4,X12)
 PHASE(R13,X5,X13)
 NEXT(six)
 JMP store
five:
 FIRST3
 PHASE(R11,X3,X11)
 PHASE(R12,X4,X12)
 NEXT(five)
 JMP store
four:
 FIRST3
 PHASE(R11,X3,X11)
 NEXT(four)
 JMP store
three:
 FIRST3
 NEXT(three)
store:
 VMOVUPD X0, (DI)
 VMOVUPD X1, 16(DI)
 VMOVUPD X2, 32(DI)
 VMOVUPD X3, 48(DI)
 VMOVUPD X4, 64(DI)
 VMOVUPD X5, 80(DI)
 RET

#define SPLIT(src1,src2,out) \
 VMOVUPD src1(SI), Y0; \
 VMOVUPD src2(SI), Y1; \
 VPERM2F128 $0x20, Y1, Y0, Y2; \
 VPERM2F128 $0x31, Y1, Y0, Y3; \
 VMOVUPD Y2, out(DI); \
 VMOVUPD Y3, out(DX)

TEXT ·splitVector(SB), NOSPLIT, $0-32
 MOVQ src+0(FP), SI
 MOVQ even+8(FP), DI
 MOVQ odd+16(FP), DX
 MOVQ n+24(FP), CX
split:
 SPLIT(0,32,0)
 SPLIT(64,96,32)
 SPLIT(128,160,64)
 SPLIT(192,224,96)
 ADDQ $256, SI
 ADDQ $128, DI
 ADDQ $128, DX
 SUBQ $8, CX
 JNZ split
 VZEROUPPER
 RET

DATA ·scale<>+0(SB)/8, $0.0078125
DATA ·scale<>+8(SB)/8, $1.0
GLOBL ·scale<>(SB), RODATA|NOPTR, $16

#define DECODE(in,out,x,y) \
 VPMOVZXBD in(SI), x; \
 VCVTDQ2PD x,y; \
 VMULPD Y4,y,y; \
 VSUBPD Y5,y,y; \
 VMOVUPD y,out(DI)

TEXT ·decodeVector(SB), NOSPLIT, $0-24
 MOVQ src+0(FP), SI
 MOVQ dst+8(FP), DI
 MOVQ n+16(FP), CX
 VBROADCASTSD ·scale<>(SB), Y4
 VBROADCASTSD ·scale<>+8(SB), Y5
decode:
 DECODE(0,0,X0,Y0)
 DECODE(4,32,X1,Y1)
 DECODE(8,64,X2,Y2)
 DECODE(12,96,X3,Y3)
 ADDQ $16, SI
 ADDQ $128, DI
 SUBQ $8, CX
 JNZ decode
 VZEROUPPER
 RET

// As in audioVector, keep I and Q together. DDC phases can read
// different positions in the input history.
TEXT ·rateVector(SB), NOSPLIT, $0-24
 MOVQ x+0(FP), SI
 MOVQ h+8(FP), BX
 MOVQ y+16(FP), DI
 MOVQ (BX), R8
 MOVQ 8(BX), R9
 MOVQ 16(BX), R10
 MOVQ 24(BX), R11
 MOVQ (SI), R12
 MOVQ 8(SI), R13
 MOVQ 16(SI), DX
 MOVQ 24(SI), BX
 XORQ AX, AX
 XORQ CX, CX
 VXORPD X0, X0, X0
 VXORPD X1, X1, X1
 VXORPD X2, X2, X2
 VXORPD X3, X3, X3
rate:
 VMOVUPD (R12)(CX*1), X7
 PHASE(R8,X0,X8)
 VMOVUPD (R13)(CX*1), X7
 PHASE(R9,X1,X9)
 VMOVUPD (DX)(CX*1), X7
 PHASE(R10,X2,X10)
 VMOVUPD (BX)(CX*1), X7
 PHASE(R11,X3,X11)
 ADDQ $16, CX
 INCQ AX
 CMPQ AX, $const_sincTaps
 JB rate
 VMOVUPD X0, (DI)
 VMOVUPD X1, 16(DI)
 VMOVUPD X2, 32(DI)
 VMOVUPD X3, 48(DI)
 RET
