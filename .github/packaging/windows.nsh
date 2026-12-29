; MyGo includes this file after the English MUI2 pages and language.
; Let NSIS match the Windows UI language for installation and removal.
!ifndef LANG_SIMPCHINESE
  !insertmacro MUI_LANGUAGE "SimpChinese"
  LangString MYGO_DESKTOP_SHORTCUT ${LANG_SIMPCHINESE} "创建桌面快捷方式"
  LangString MYGO_APP_RUNNING ${LANG_SIMPCHINESE} "$(^NameDA) 正在运行。是否关闭并继续？"
  LangString MYGO_APP_STILL_RUNNING ${LANG_SIMPCHINESE} "$(^NameDA) 仍在运行。请先退出程序，然后重试。"
!endif

!macro customInstall
  CreateShortCut "$SENDTO\dezirotransito.lnk" "$INSTDIR\dezirotransito.exe" "--collect"
!macroend

!macro customUnInstall
  Push "$SENDTO\dezirotransito.lnk"
  Call un.DeleteShortcut
!macroend
