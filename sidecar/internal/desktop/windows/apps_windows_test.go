package windows

import (
	"context"
	"testing"
	"time"

	"github.com/icodehq/icode-dive/sidecar/internal/desktop"
)

func TestAppIdentityOwns(t *testing.T) {
	t.Setenv("SystemRoot", `C:\WINDOWS`)
	store := appIdentity{modelID: "Microsoft.WindowsNotepad_8wekyb3d8bbwe!App", exe: `C:\Program Files\WindowsApps\Microsoft.WindowsNotepad_11\Notepad\Notepad.exe`}
	plus := appIdentity{exe: `C:\Program Files\Notepad++\notepad++.exe`}
	webApp := appIdentity{modelID: "Chrome._crx_abc", exe: `C:\Program Files\Google\Chrome\Application\chrome.exe`}
	chrome := appIdentity{modelID: "Chrome", exe: webApp.exe}
	for name, tc := range map[string]struct {
		want   appIdentity
		window appIdentity
		owns   bool
	}{
		"store app by id":             {appIdentity{modelID: "microsoft.windowsnotepad_8wekyb3d8bbwe!App", name: "Blocco note"}, store, true},
		"other app":                   {appIdentity{modelID: "Microsoft.WindowsNotepad_8wekyb3d8bbwe!App", name: "Blocco note"}, plus, false},
		"system program in the Store": {appIdentity{exe: `C:\Windows\System32\notepad.exe`}, store, true},
		"same program":                {appIdentity{exe: `c:\program files\notepad++\Notepad++.exe`}, plus, true},
		"known folder id":             {appIdentity{modelID: `{6D809377-6AF0-444B-8957-A3773F02200E}\Notepad++\notepad++.exe`}, plus, true},
		"launcher above the version":  {appIdentity{exe: `C:\Apps\Slack\slack.exe`}, appIdentity{exe: `C:\Apps\Slack\app-4.1\slack.exe`}, true},
		"same file name elsewhere":    {appIdentity{exe: `C:\Apps\A\client.exe`}, appIdentity{exe: `C:\Apps\B\client.exe`}, false},
		"browser":                     {appIdentity{exe: chrome.exe, name: "Google Chrome"}, chrome, true},
		"web app is not its browser":  {appIdentity{exe: chrome.exe, name: "Google Chrome"}, webApp, false},
		"by process name":             {appIdentity{name: "Spotify"}, appIdentity{exe: `D:\x\Spotify.exe`}, true},
		"nothing known":               {appIdentity{}, appIdentity{}, false},
	} {
		if got := tc.want.owns(tc.window); got != tc.owns {
			t.Errorf("%s: owns = %v", name, got)
		}
	}
	explorer := identifyApp(desktop.InstalledApp{Name: "File Explorer", Launch: `shell:AppsFolder\Microsoft.Windows.Explorer`})
	if !explorer.owns(appIdentity{exe: `C:\Windows\explorer.exe`}) {
		t.Errorf("File Explorer is not recognized: %+v", explorer)
	}
	if id := identifyApp(desktop.InstalledApp{Name: "chrome", Launch: `C:\dev\chrome`}); id.name != "" {
		t.Errorf("a path must be matched by path only: %+v", id)
	}
}

// Read-only: it lists apps and windows and touches none.
func TestListAppsReadsTheStartMenu(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	b := &Bridge{}
	apps, err := b.ListApps(ctx)
	if err != nil || len(apps) == 0 {
		t.Skipf("no Start menu here: %d apps, %v", len(apps), err)
	}
	for _, app := range apps {
		if app.Name == "" || len(app.Launch) <= len(appsFolderPrefix) {
			t.Fatalf("incomplete app %+v", app)
		}
	}
	if _, err := b.AppWindows(ctx, apps[0]); err != nil {
		t.Fatal(err)
	}
}
