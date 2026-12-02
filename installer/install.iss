; Inno Setup 脚本：生成 Windows 一键安装包
; 构建方式见根目录 build.bat

#define MyAppName "招聘助手"
#define MyAppVersion "0.1.0"
#define MyAppExeName "boss-mcp.exe"

[Setup]
AppName={#MyAppName}
AppVersion={#MyAppVersion}
AppPublisher=招聘助手
DefaultDirName={localappdata}\BossRecruiter
; 强制使用用户目录，不显示选目录页，避免 HR 选到 Program Files 触发权限错误
UsePreviousAppDir=no
DisableDirPage=yes
DefaultGroupName={#MyAppName}
OutputDir=..\dist
OutputBaseFilename=招聘助手Setup
Compression=lzma
SolidCompression=yes
PrivilegesRequired=lowest
DisableProgramGroupPage=yes
WizardStyle=modern

[Files]
Source: "..\dist\{#MyAppExeName}"; DestDir: "{app}"; DestName: "{#MyAppExeName}"; Flags: ignoreversion
Source: "..\README.md"; DestDir: "{app}"; Flags: ignoreversion

[Icons]
Name: "{group}\豆包接入说明"; Filename: "{app}\{#MyAppExeName}"; Parameters: "doubao-guide"
Name: "{group}\卸载招聘助手"; Filename: "{uninstallexe}"

[Run]
Filename: "{app}\{#MyAppExeName}"; Parameters: "install-workbuddy"; Flags: runhidden nowait; Description: "自动注册 WorkBuddy MCP（安装后请在连接器点“信任”）"
Filename: "{app}\{#MyAppExeName}"; Parameters: "doubao-guide"; Flags: runhidden nowait; Description: "打开豆包接入说明"
