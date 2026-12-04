#include "textflag.h"

TEXT ·entry(SB), NOSPLIT, $0-8
	LEAQ deziro_copy(SB), AX
	MOVQ AX, ret+0(FP)
	RET

TEXT ·compareEntry(SB), NOSPLIT, $0-8
	LEAQ deziro_compare(SB), AX
	MOVQ AX, ret+0(FP)
	RET

TEXT ·renameEntry(SB), NOSPLIT, $0-8
	LEAQ deziro_rename(SB), AX
	MOVQ AX, ret+0(FP)
	RET
