#!/usr/bin/perl
# 시험판 스크립트(scripts/host-preview)를 정식판으로 바꿔 표준 출력에 쓴다. 사용: transform.pl <파일이름> < 원본 > 결과
# 시험판 설치·업데이트·롤백 로직을 그대로 쓰고(코드 중복 없음) 이름·경로·실행 인자만 바꾼다.
# 실패하면(바꿀 곳의 개수가 다르거나, 모르는 파일이거나, 시험판 흔적이 남으면) 아무것도 쓰지 않고 1로 끝난다.
# 그래서 시험판 스크립트가 바뀌면 이 표를 함께 고칠 때까지 정식판 빌드가 멈춘다.
use strict;
use warnings;

my $name = shift @ARGV or die "사용: transform.pl <파일이름>\n";
local $/;
my $s = <STDIN>;

# 정식판 실행 인자(edition release, app.railpun.ch 출처). -state는 주지 않는다: OS 기본 상태 폴더를 쓴다
# (Linux ~/.hatch, Windows %APPDATA%\Railpunch). 설치 폴더와 시험판 상태 폴더와 섞이지 않는다.
my $preview_args = '-host-preview -addr 127.0.0.1:14317 -origin http://127.0.0.1:14317';
my $release_args = '-host-release -edition release -addr 127.0.0.1:14317 -origin http://127.0.0.1:14317,https://app.railpun.ch';

# [바꿀 글, 새 글, 정확한 개수]. 파일별 규칙 뒤에 공통 이름 규칙을 적용한다.
my %rules = (
  'install.sh' => [
    ['ExecStart=', q{ExecStartPre=-/bin/sh -c 'if test -f .updates/manual; then exit 0; elif test -f .updates/starting && test -x ./railpunch.prev; then exec ./railpunch.prev host-update; else exec ./railpunch host-update; fi'} . "\nExecStart=", 1],
    ['Railpunch private host preview', 'Railpunch host', 1],
    [$preview_args, $release_args, 1],
    [' -state "%h/.local/share/railpunch-preview/state"', '', 1],
    [' -state "$base/state"', '', 1],
    ['mkdir -p "$base/state" "$unit"', 'mkdir -p "$base" "$unit"', 1],
  ],
  'codex-sandbox.sh' => [],
  'connect.html' => [],
  'connect.js' => [
    ["'/api/preview-login'", "'/api/host-login'", 1],
  ],
  'start-host.cmd' => [
    ['call :pick current.txt', join("\n",
      'call :pick current.txt',
      'if exist ".updates\manual" goto update_done',
      'if exist ".updates\starting" call :pick previous.txt',
      'if not defined HOST goto update_done',
      'if exist ".updates\starting" goto apply_update',
      'if not exist ".updates\pending.json" goto update_done',
      ':apply_update',
      '"%HOST%\railpunch.exe" host-update',
      'call :pick current.txt',
      'if exist ".updates\manual" goto update_done',
      ':update_done'), 1],
    ['start "Railpunch Preview"', 'start "Railpunch"', 1],
    [$preview_args, $release_args, 2],
    [qq{set "RP_STATE=%~dp0state"\n}, '', 1],
    [' -state "%%RP_STATE%%"', '', 1],
    [q{ -state '+$q+$env:RP_STATE+$q+'}, '', 1],
  ],
  'approve.cmd' => [
    [' -state "%~dp0state"', '', 1],
  ],
  'install.cmd' => [
    [qq{if not exist "%BASE%\\state" mkdir "%BASE%\\state"\n}, '', 1],
    [qq{if not exist "%BASE%\\state" goto nodir\n}, '', 1],
  ],
  'rollback.cmd' => [],
  'autostart.cmd' => [],
);
my @common = (
  ['railpunch-preview', 'railpunch'],     # Linux 서비스·설치 폴더·승인 명령·AppArmor 정책 이름
  ['RailpunchPreview', 'Railpunch'],      # Windows 설치 폴더(%LOCALAPPDATA%)·Run 키 이름
);

my $list = $rules{$name};
defined $list or die "transform: 정식판 규칙이 없는 파일입니다: $name (scripts/host-release/transform.pl에 규칙을 더하세요)\n";
for my $r (@$list) {
  my ($old, $new, $want) = @$r;
  my $n = () = $s =~ /\Q$old\E/g;
  $n == $want or die "transform: $name에서 「$old」가 $want번이 아니라 ${n}번 나옵니다. 시험판 스크립트가 바뀌었는지 확인하세요.\n";
  $s =~ s/\Q$old\E/$new/g;
}
for my $r (@common) {
  my ($old, $new) = @$r;
  $s =~ s/\Q$old\E/$new/g;
}

# 남으면 안 되는 시험판 흔적: 시험판 이름·인자·별도 상태 폴더
for my $bad (qr/preview/i, qr/-state\b/, qr/RP_STATE/, qr{[\\/]state"}) {
  $s =~ $bad and die "transform: $name에 시험판 흔적($bad)이 남았습니다.\n";
}
print $s;
