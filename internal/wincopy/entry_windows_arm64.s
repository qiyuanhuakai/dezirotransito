#include "textflag.h"

TEXT ·entry(SB), NOSPLIT, $0-8
	MOVD $deziro_copy(SB), R0
	MOVD R0, ret+0(FP)
	RET

TEXT ·compareEntry(SB), NOSPLIT, $0-8
	MOVD $deziro_compare(SB), R0
	MOVD R0, ret+0(FP)
	RET

TEXT ·renameEntry(SB), NOSPLIT, $0-8
	MOVD $deziro_rename(SB), R0
	MOVD R0, ret+0(FP)
	RET
