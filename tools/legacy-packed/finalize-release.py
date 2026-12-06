"""Finalize Windows DevKit and produce the three deliverables.
Requires completed compressed-records.json, real verification log, and compiled EXEs.
Usage: python finalize-release.py WORK_DIR SOURCE_DIR OUTPUT_DIR
"""
import argparse,hashlib,html,json,os,pathlib,re,shutil,zipfile
P=pathlib.Path
ap=argparse.ArgumentParser(description=__doc__);ap.add_argument('work',type=P);ap.add_argument('source',type=P);ap.add_argument('out',type=P);a=ap.parse_args()
W=a.work;S=a.source;O=a.out;R=W/'compressed'/'DevKit';O.mkdir(parents=True,exist_ok=True)
rec=json.loads((W/'compressed-records.json').read_text());dedup=json.loads((W/'dedup.json').read_text());verify=(W/'verify-final.log').read_text();assert len(rec)==15 and 'DONE 15' in (W/'compression.log').read_text();assert 'BUILD_PASS' in (W/'build-final.log').read_text()
notes={
'go':'Go SDK Windows x64; исходники стандартной библиотеки сохранены. Исключены upstream-набор тестов компилятора и HTML-документация.',
'fairy':'Fairy 0.1.35; автономный комплект Go vendor и лицензии.',
'gio':'Gio UI 0.10.3; исходники и vendor. Отдельный Linux C SDK не входит.',
'node':'Node.js Windows x64 и npm.',
'python':'CPython Windows x64: embedded runtime, SDK, заголовки, импортные библиотеки, pip.',
'cmake':'CMake Windows x64, модули, CTest и CPack; исходный дистрибутив сохранён.',
'ninja':'Ninja Windows x64 и лицензия.',
'graphviz':'Graphviz Windows x64, плагины и библиотеки.',
'rust':'rustc, Cargo, rust-std x86_64-pc-windows-gnu, rust-mingw, rustfmt, Clippy; необязательные компоненты и rust-docs исключены.',
'mingw':'LLVM/Clang/LLD, UCRT, MinGW-w64. Сохранены Windows-целевые архитектуры и имена инструментов.',
'dotnet':'.NET SDK 10.0.404, ASP.NET Core, WPF, WinForms, локальный NuGet с четырьмя runtime/ILLink пакетами.',
'powershell':'PowerShell portable Windows x64.',
'flask':'Flask 3.1.3 и зависимости; MarkupSafe с исходным Python fallback. Wheelhouse неполный, нативная проверка не выполнена.',
'typescript':'TypeScript 5.8.3, компилятор и стандартные декларации.',
'git':'Оригинальный PortableGit SFX сохранён в Data/Incoming; доступный Linux-распаковщик не поддержал архив. Не активирован и не выполняется DevKit.'}
for x in rec:
 x['notes']=notes[x['id']]
 if x['entry']:
  assert f'VERIFY_PASS {x["id"]} {x["files"]} ' in verify,x['id']
  x['status']='content_verified_linux_native_windows_pending'
  x['descriptor_schema']=2
 else:x['status']='incoming_not_activated';x['descriptor_schema']=None
assert 'AGP_PLUGIN_PASS' in verify and 'VERIFY_END' in verify and 'VERIFY_FAIL' not in verify
shutil.copy2(S/'dist'/'DevKit'/'AI DevKit.exe',R/'AI DevKit.exe')
def sha(p):
 with p.open('rb') as f:return hashlib.file_digest(f,'sha256').hexdigest()
for x in rec:assert sha(R/x['object_path'])==x['object_sha256']
active=[x for x in rec if x['entry']]
meta={'schema':1,'plugin_id':'ai-devkit','devkit_version':'0.5.3','gateway_milestone':'M3.14.11','platform':'windows-amd64','root':'DevKit','executable':'AI DevKit.exe','executable_sha256':sha(R/'AI DevKit.exe'),'package_count':len(rec),'active_package_count':len(active),'incoming_package_count':len(rec)-len(active),'file_count':sum(x['files'] for x in active),'packed_objects_bytes':sum(x['container_bytes'] for x in active),'uncompressed_objects_bytes':sum(x['uncompressed_container_bytes'] for x in active),'expanded_payload_bytes':sum(x['expanded_bytes'] for x in active),'incoming_bytes':sum(x['container_bytes'] for x in rec if not x['entry']),'compression_hot':'ZIP Zstandard method 93 level 3 + Store','compression_cold':'ZIP Zstandard method 93 level 19 + Store','decoder_window_limit_bytes':8388608,'cache_limit_default_bytes':8589934592,'cache_autoclean_enabled':False,'old_zip_schema_supported':True,'native_windows_tested':False,'automatic_network_update_enabled':False,'dedup_measurement':dedup,'packages':rec}
b=json.dumps(meta,ensure_ascii=False,indent=2)+'\n';(R/'DevKit.json').write_text(b,encoding='utf-8')
# The text view is generated from exactly the same fields, with no omission.
labels={'schema':'Схема','plugin_id':'Идентификатор','devkit_version':'Версия DevKit','gateway_milestone':'Веха Gateway','platform':'Платформа','root':'Каталог','executable':'Исполняемый файл','executable_sha256':'SHA-256 EXE','package_count':'Всего позиций','active_package_count':'Активных контейнеров','incoming_package_count':'Входящих неактивированных','file_count':'Файлов SDK','packed_objects_bytes':'Сжатый объём объектов, байт','uncompressed_objects_bytes':'Несжатые контейнеры, байт','expanded_payload_bytes':'Распакованный объём, байт','incoming_bytes':'Входящий объём, байт','compression_hot':'Горячий профиль','compression_cold':'Холодный профиль','decoder_window_limit_bytes':'Окно декодирования, байт','cache_limit_default_bytes':'Лимит кэша по умолчанию, байт','cache_autoclean_enabled':'Автоочистка','old_zip_schema_supported':'Старый формат ZIP поддерживается','native_windows_tested':'Windows нативно проверено','automatic_network_update_enabled':'Сетевые обновления автоматически','dedup_measurement':'Измерение дубликатов','id':'ID','version':'Версия','kind':'Тип','status':'Статус','logical_path':'Логический путь','entry':'Точка входа','object_path':'Физический объект','object_sha256':'SHA-256 объекта','container_bytes':'Размер контейнера, байт','expanded_bytes':'Распакованный размер, байт','files':'Файлов','file_list_sha256':'SHA-256 списка файлов','notes':'Описание','omitted_count':'Исключённых файлов','omitted_bytes':'Исключённый объём, байт','uncompressed_container_bytes':'Размер без сжатия, байт','temperature':'Температура','compression':'Сжатие','descriptor_schema':'Схема дескриптора','bytes':'Суммарный объём файлов, байт','duplicate_paths':'Повторяющихся путей','duplicate_bytes':'Повторяющийся объём, байт'}
lines=['AI DevKit — описание комплекта (тот же набор данных, что DevKit.json)','']
def render(k,v,indent=''):
 label=labels.get(k,k)
 if isinstance(v,dict):
  lines.append(indent+label+' ['+k+']:')
  for sub,value in v.items():render(sub,value,indent+'  ')
 else:lines.append(indent+label+' ['+k+']: '+json.dumps(v,ensure_ascii=False))
for k,v in meta.items():
 if k=='packages':
  for p in v:
   lines.extend(['','='*64, p['id']+' '+p['version']]);[render(q,x) for q,x in p.items()]
 else:render(k,v)
(R/'DevKit.txt').write_text('\n'.join(lines)+'\n',encoding='utf-8-sig')
for n in ('DevKit.json','DevKit.txt'):shutil.copy2(R/n,S/'docs'/n)
# Update only document title and insert a new authoritative section; preserve approved CSS.
summary=f'''## Актуальное состояние M3.14.11 / AI DevKit 0.5.3\n\n- Поставка: три ZIP. Gateway отдельно, DevKit отдельно (единый каталог `DevKit`), исходный код + сопровождение. Старые `AI DevKit`/`devkit` поддерживаются; два разных плагина отклоняются.\n- Хранилище: существующая иерархия, неизменяемые SHA-256 объекты `Data/Storage/<hash>.zip`; schema 2, ZIP method 93 (Zstandard), горячий уровень 3 и холодный 19, Store для уже сжатых форматов. Старые schema 1 Store/Deflate читаются. Декодер Go 1.27.4 `internal/zstd` включён с BSD-лицензией, один переиспользуемый экземпляр на операцию, окно до 8 МиБ. Сжатие на упаковочном стенде libzstd 1.5.7; DLL/драйвер/процесс в runtime не требуется.\n- `DevKit.json` и `DevKit.txt` сформированы из единого реестра. Дескрипторы версий и активные селекторы остаются авторитетными; описание агрегирует состояние поставки. Индексация Pebble/Roaring64 остаётся планом. Автоочистка и сетевые обновления выключены, постоянная защита экспортированных путей сохранена.\n- {len(active)} сжатых пакетов ({meta['file_count']} файлов) и PortableGit в статусе incoming (не активирован). Несжатые контейнеры {meta['uncompressed_objects_bytes']} байт, сжатые {meta['packed_objects_bytes']} байт; исходный PortableGit {meta['incoming_bytes']} байт. Linux SDK и дубликаты инсталляторов исключены. Измерено {dedup['duplicate_paths']} одинаковых по SHA-256 путей, {dedup['duplicate_bytes']} байт; необходимые пути сохранены. Go test/doc и Rust docs/необязательные компоненты исключены; нативная Windows-квалификация после такой комплектации ещё нужна.\n- Полный `go test`, `go vet`, сборка Windows x64, процессный AGP-поиск и распаковка/проверка всех {len(active)} пакетов на Linux прошли. Windows runtime не испытан.\n- Патчи: остановить Gateway и внешние клиенты DevKit; накладывать новые объекты и дескрипторы поверх `DevKit`, не включать `Data/Cache`, `Data/Registry` и `Data/Temp`, не удалять предыдущие объекты и пользовательские данные. Новые активные версии должны квалифицироваться, существующие закреплённые версии сохраняются.\n- Полный комплект включает все имеющиеся и упакованные SDK, а не все позиции целевого каталога. Не добавлены отсутствующие дистрибутивы. Git требует распаковки SFX отдельным доверенным инструментом.\n\n'''
p=S/'README.md';s=p.read_text();s=s.replace('# AI Gateway M3.14.10 / AI DevKit 0.5.2','# AI Gateway M3.14.11 / AI DevKit 0.5.3',1);s=s.replace('\n\n','\n\n'+summary,1);p.write_text(s)
p=S/'docs'/'Свод проекта.md';s=p.read_text();s=s.replace('M3.14.10 / AI DevKit 0.5.2 — свод проекта','M3.14.11 / AI DevKit 0.5.3 — свод проекта',1);s=s.replace('\n\n','\n\n'+summary,1);p.write_text(s)
block='<section><h2>Актуальное состояние M3.14.11 / DevKit 0.5.3</h2><p>Единый подключаемый каталог <code>DevKit</code>, 14 сжатых пакетов и PortableGit в ожидании импорта. Сохранены иерархия, CAS, AGP и защитный рабочий кэш. Zstandard ZIP schema 2, hot 3 / cold 19; старый ZIP schema 1 совместим. Pebble и Roaring64 — последующий индексный слой. Нативное исполнение Windows ещё не проверено. Подробный перечень: <code>DevKit.json</code> и <code>DevKit.txt</code>.</p></section>'
for n in ('Стек.html','Архитектура.html'):
 p=S/'docs'/n;s=p.read_text();s=s.replace('M3.14.10','M3.14.11',1).replace('0.5.2','0.5.3',1);s=s.replace('</header>','</header>'+block,1);p.write_text(s)
# Release readme. No old runtime state or plugin in the Gateway archive.
readme='''AI Gateway M3.14.11 (Windows x64)\n\nРаспакуйте в отдельный каталог. Запустите AI Gateway.exe.\nDevKit подключается отдельно: распакуйте AI-DevKit-0.5.3-Full.zip в тот же каталог, чтобы рядом с AI Gateway.exe появился DevKit\\AI DevKit.exe.\nНе смешивайте старые папки AI DevKit/devkit с новой DevKit. Сохраните прежнюю установку отдельно.\nУстановки SDK, загрузок при запуске и глобального PATH нет.\nПроверка: офлайн-кросс-компиляция и Linux-тесты; Windows GUI и SDK нативно не испытаны.\nНастройки провайдеров задаются пользователем.\n'''
def archive(path,items):
 with zipfile.ZipFile(path,'x',compression=zipfile.ZIP_DEFLATED,compresslevel=9,allowZip64=True) as z:
  for f,n in sorted(items,key=lambda q:q[1]):
   # Already-compressed CAS objects and SFX are stored as-is.
   z.write(f,n,compress_type=zipfile.ZIP_STORED if f.suffix=='.zip' or n.endswith('.7z.exe') else zipfile.ZIP_DEFLATED,compresslevel=9)
 with zipfile.ZipFile(path) as z:
  if z.testzip() is not None:raise RuntimeError('output CRC')
 print('ARCHIVE',path.name,path.stat().st_size,sha(path),flush=True)
# Separate source archive excludes external SDK and generated build output.
(S/'RELEASE-README.txt').write_text(readme,encoding='utf-8-sig')
archive(O/'AI-Gateway-M3.14.11-Build.zip',[(S/'dist'/'AI Gateway.exe','AI Gateway.exe'),(S/'gateway.example.cfg','gateway.example.cfg'),(S/'gateway.model-only.example.cfg','gateway.model-only.example.cfg'),(S/'RELEASE-README.txt','README.txt')])
exclude={'vendor','dist','.git','__pycache__'}
archive(O/'AI-Gateway-M3.14.11-Source.zip',[(p,'AI Gateway M3.14.11/'+p.relative_to(S).as_posix()) for p in S.rglob('*') if p.is_file() and not any(q in exclude for q in p.relative_to(S).parts)])
archive(O/'AI-DevKit-0.5.3-Full.zip',[(p,'DevKit/'+p.relative_to(R).as_posix()) for p in R.rglob('*') if p.is_file()])
print('RELEASE_PASS',flush=True)
