; The Windows installer: per user, no admin, a Start Menu entry, gockup on the
; PATH and an uninstaller. iscc /DVersion=0.1.0 /DArch=amd64 /DBin=dir\gockup.exe
; /DOut=dir packaging\gockup.iss
[Setup]
; the same id upgrades in place
AppId={{4C0E5A0B-5C0F-4C56-9E39-2B7B1E6F3D7A}
AppName=gockup
AppVersion={#Version}
AppPublisher=lichdotdev
AppPublisherURL=https://github.com/lichdotdev/gockup
AppSupportURL=https://github.com/lichdotdev/gockup/issues
PrivilegesRequired=lowest
DefaultDirName={autopf}\gockup
DisableProgramGroupPage=yes
DisableDirPage=yes
#if Arch == "arm64"
ArchitecturesAllowed=arm64
ArchitecturesInstallIn64BitMode=arm64
#else
ArchitecturesAllowed=x64compatible
ArchitecturesInstallIn64BitMode=x64compatible
#endif
OutputDir={#Out}
OutputBaseFilename=gockup_windows_{#Arch}_setup
SetupIconFile=gockup.ico
UninstallDisplayIcon={app}\gockup.exe
WizardStyle=modern
Compression=lzma2
SolidCompression=yes
CloseApplications=yes
ChangesEnvironment=yes

[Files]
Source: "{#Bin}"; DestDir: "{app}"; DestName: "gockup.exe"; Flags: ignoreversion
Source: "..\LICENSE"; DestDir: "{app}"
Source: "..\appicons\LICENSE-lobe-icons"; DestDir: "{app}"

[Icons]
Name: "{autoprograms}\gockup"; Filename: "{app}\gockup.exe"

[Registry]
Root: HKCU; Subkey: "Environment"; ValueType: expandsz; ValueName: "Path"; ValueData: "{olddata};{app}"; Check: NotOnPath

[Run]
Filename: "{app}\gockup.exe"; Description: "Launch gockup"; Flags: nowait postinstall skipifsilent

[Code]
function NotOnPath: Boolean;
var
  Path: String;
begin
  Result := not RegQueryStringValue(HKCU, 'Environment', 'Path', Path)
    or (Pos(';' + Uppercase(ExpandConstant('{app}')) + ';', ';' + Uppercase(Path) + ';') = 0);
end;

procedure CurUninstallStepChanged(Step: TUninstallStep);
var
  Path: String;
begin
  if (Step = usPostUninstall) and RegQueryStringValue(HKCU, 'Environment', 'Path', Path) then
    if StringChangeEx(Path, ';' + ExpandConstant('{app}'), '', True) > 0 then
      RegWriteExpandStringValue(HKCU, 'Environment', 'Path', Path);
end;
