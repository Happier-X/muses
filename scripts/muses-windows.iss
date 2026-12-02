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
Compression=lzma2
SolidCompression=yes
CloseApplications=yes
RestartApplications=no
SetupIconFile=..\windows-nsh\muses.ico
UninstallDisplayIcon={app}\Muses.exe

[Files]
Source: "{#PayloadPath}\*"; DestDir: "{app}"; Flags: ignoreversion recursesubdirs createallsubdirs

[Icons]
Name: "{autoprograms}\Muses"; Filename: "{app}\Muses.exe"; WorkingDir: "{app}"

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
