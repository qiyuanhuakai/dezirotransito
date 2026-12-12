; MyGo includes this file after the English MUI2 pages and language.
; Let NSIS match the Windows UI language for installation and removal.
!ifndef LANG_SIMPCHINESE
  !insertmacro MUI_LANGUAGE "SimpChinese"
  LangString MYGO_DESKTOP_SHORTCUT ${LANG_SIMPCHINESE} "创建桌面快捷方式"
!endif

LangString DEZIRO_RUNNING ${LANG_ENGLISH} "$(^NameDA) is running. Close it to continue?"
LangString DEZIRO_RUNNING ${LANG_SIMPCHINESE} "$(^NameDA) 正在运行。是否关闭并继续？"
LangString DEZIRO_STUCK ${LANG_ENGLISH} "$(^NameDA) is still running. Quit it, then try again."
LangString DEZIRO_STUCK ${LANG_SIMPCHINESE} "$(^NameDA) 仍在运行。请先退出程序，然后重试。"

!macro customInstall
  CreateShortCut "$SENDTO\dezirotransito.lnk" "$INSTDIR\dezirotransito.exe" "--collect"
!macroend

!macro customUnInstall
  Push "$SENDTO\dezirotransito.lnk"
  Call un.DeleteShortcut
!macroend
