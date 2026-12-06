!macro customInstall
  CreateShortCut "$SENDTO\dezirotransito.lnk" "$INSTDIR\dezirotransito.exe" "--collect"
!macroend

!macro customUnInstall
  Push "$SENDTO\dezirotransito.lnk"
  Call un.DeleteShortcut
!macroend
