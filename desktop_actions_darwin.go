package main

import (
	"path/filepath"

	"github.com/ebitengine/purego"
	"github.com/ebitengine/purego/cstrings"
	"github.com/ebitengine/purego/objc"
	"github.com/egoist/mygo"
)

func desktopLaunchArgs(args []string) []string { return args }

func (a *application) registerDesktopActions() error {
	sel := objc.RegisterName
	bundle := objc.ID(objc.GetClass("NSBundle")).Send(sel("mainBundle"))
	servicesKey := objc.ID(objc.GetClass("NSString")).Send(sel("stringWithUTF8String:"), "NSServices")
	if bundle.Send(sel("objectForInfoDictionaryKey:"), servicesKey) == 0 {
		return nil
	}
	class, err := objc.RegisterClass("DTFinderServices", objc.GetClass("NSObject"), nil, nil, []objc.MethodDef{{
		Cmd: sel("collectFiles:userData:error:"),
		Fn: func(_ objc.ID, _ objc.SEL, board objc.ID, _ objc.ID, failure *objc.ID) {
			if failure != nil {
				*failure = 0
			}
			paths := finderServicePaths(board)
			if len(paths) > 0 {
				mygo.RunOnMain(func() {
					a.add(paths)
					a.show("")
				})
			}
		},
	}})
	if err != nil {
		return err
	}
	app := objc.ID(objc.GetClass("NSApplication")).Send(sel("sharedApplication"))
	app.Send(sel("setServicesProvider:"), objc.ID(class).Send(sel("new")))
	if symbol, err := purego.Dlsym(purego.RTLD_DEFAULT, "NSUpdateDynamicServices"); err == nil {
		var updateServices func()
		purego.RegisterFunc(&updateServices, symbol)
		updateServices()
	}
	return nil
}

func finderServicePaths(board objc.ID) []string {
	sel := objc.RegisterName
	classes := objc.ID(objc.GetClass("NSArray")).Send(sel("arrayWithObject:"), objc.GetClass("NSURL"))
	urls := board.Send(sel("readObjectsForClasses:options:"), classes, objc.ID(0))
	count := uintptr(urls.Send(sel("count")))
	var paths []string
	for i := range count {
		url := urls.Send(sel("objectAtIndex:"), i)
		if !objc.Send[bool](url, sel("isFileURL")) {
			continue
		}
		path := cstrings.NSStringToString(url.Send(sel("filePathURL")).Send(sel("path")))
		if filepath.IsAbs(path) {
			paths = append(paths, path)
		}
	}
	return paths
}
