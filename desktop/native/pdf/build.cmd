@echo off
setlocal
call "%ProgramFiles%\Microsoft Visual Studio\2022\Community\VC\Auxiliary\Build\vcvars64.bat" || exit /b 1
cl /nologo /std:c++20 /EHsc /O2 /MT /guard:cf /DWIN32_LEAN_AND_MEAN "%~dp0render.cpp" /Fe:ReviewPdf.exe windowsapp.lib shcore.lib shlwapi.lib d3d11.lib d2d1.lib windows.data.pdf.lib ole32.lib /link /guard:cf /CETCOMPAT
