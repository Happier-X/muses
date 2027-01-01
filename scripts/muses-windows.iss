#ifndef AppVersion
  #error AppVersion is required
#endif

[Setup]
AppId=com.muses.player
AppName=Muses
AppVersion={#AppVersion}
DefaultDirName={localappdata}\Programs\Muses
DefaultGroupName=Muses
PrivilegesRequired=lowest
ArchitecturesAllowed=x64compatible
OutputDir={#OutputPath}
OutputBaseFilename=Muses-v{#AppVersion}-setup
Compression=lzma2/ultra
SolidCompression=yes
CloseApplications=yes
RestartApplications=no
DisableFinishedPage=no
SetupIconFile=..\mygo-client\muses.ico
UninstallDisplayIcon={app}\Muses.exe

[Messages]
FinishedHeadingLabel=[name] 安装完成
FinishedLabelNoIcons=[name] 已安装到这台电脑。
FinishedLabel=[name] 已安装到这台电脑。你可以通过快捷方式打开应用。
ClickFinish=点击“完成”退出安装向导。
ButtonFinish=完成(&F)

[Tasks]
Name: "desktopicon"; Description: "创建桌面快捷方式(&D)"; Flags: unchecked

[Files]
Source: "{#PayloadPath}\Muses.exe"; DestDir: "{app}"; Flags: ignoreversion
Source: "{#PayloadPath}\decoder\*"; DestDir: "{app}\decoder"; Flags: ignoreversion recursesubdirs createallsubdirs
Source: "{#PayloadPath}\lxscripts\*"; DestDir: "{app}\lxscripts"; Flags: ignoreversion recursesubdirs createallsubdirs
Source: "..\mygo-client\muses.ico"; DestDir: "{app}"; Flags: ignoreversion

[InstallDelete]
Type: files; Name: "{app}\decoder\avdevice-62.dll"
Type: files; Name: "{app}\decoder\swscale-9.dll"
Type: files; Name: "{app}\engine\MusesEngine\app\muses-audio.exe"

[Icons]
Name: "{autoprograms}\Muses"; Filename: "{app}\Muses.exe"; WorkingDir: "{app}"; IconFilename: "{app}\muses.ico"
Name: "{autodesktop}\Muses"; Filename: "{app}\Muses.exe"; WorkingDir: "{app}"; IconFilename: "{app}\muses.ico"; Tasks: desktopicon

[Run]
Filename: "{app}\Muses.exe"; WorkingDir: "{app}"; Description: "启动 Muses(&L)"; Flags: postinstall nowait skipifsilent

[Code]
const
  LegacyUpgradeCode = '{5D86C48D-082D-4CB1-911F-17F7FE6676C5}';
  NoMoreProducts = 259;

function MsiEnumRelatedProducts(UpgradeCode: string; Reserved, Index: Cardinal;
  ProductCode: string): Cardinal;
  external 'MsiEnumRelatedProductsW@msi.dll stdcall';

function PrepareToInstall(var NeedsRestart: Boolean): string;
var
  ProductCode: string;
  Status: Cardinal;
  ExitCode: Integer;
begin
  ProductCode := StringOfChar(#0, 39);
  Status := MsiEnumRelatedProducts(LegacyUpgradeCode, 0, 0, ProductCode);
  while Status = 0 do
  begin
    SetLength(ProductCode, 38);
    if not ShellExec('runas', ExpandConstant('{sys}\msiexec.exe'),
      '/x ' + ProductCode + ' /passive /norestart', '', SW_SHOWNORMAL,
      ewWaitUntilTerminated, ExitCode) then
    begin
      Result := '无法启动旧版 Muses 卸载程序（' + IntToStr(ExitCode) + '）。';
      Exit;
    end;
    if ExitCode = 3010 then
    begin
      NeedsRestart := True;
      Result := '请重启 Windows，再运行此安装包。';
      Exit;
    end;
    if ExitCode <> 0 then
    begin
      Result := '旧版 Muses 卸载失败（' + IntToStr(ExitCode) + '）。';
      Exit;
    end;
    ProductCode := StringOfChar(#0, 39);
    Status := MsiEnumRelatedProducts(LegacyUpgradeCode, 0, 0, ProductCode);
  end;
  if Status <> NoMoreProducts then
    Result := '无法检查旧版 Muses 安装状态（' + IntToStr(Status) + '）。';
end;
