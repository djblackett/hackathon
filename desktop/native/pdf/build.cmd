@echo off
setlocal
call "%ProgramFiles%\Microsoft Visual Studio\2022\Community\VC\Auxiliary\Build\vcvars64.bat" || exit /b 1
cl /nologo /std:c++20 /EHsc /O2 /MT /DWIN32_LEAN_AND_MEAN "%~dp0render.cpp" /Fe:ReviewPdf.exe windowsapp.lib shcore.lib shlwapi.lib
