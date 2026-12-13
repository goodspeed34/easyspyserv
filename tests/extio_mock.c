/* SPDX-License-Identifier: GPL-3.0-only */
#include <windows.h>
#include <stdint.h>
typedef int (__cdecl *callback)(int,int,float,void *);
static callback deliver;
__declspec(dllexport) unsigned char WINAPI InitHW(char *a,char *b,int *type){
    a[0]=b[0]=0;*type=3;return 1;
}
__declspec(dllexport) void WINAPI SetCallback(callback fn){deliver=fn;}
__declspec(dllexport) unsigned char WINAPI OpenHW(void){return 1;}
__declspec(dllexport) long WINAPI GetHWSR(void){return 2400000;}
__declspec(dllexport) int WINAPI StartHW(long hz){
    if(!deliver || hz!=100000000)return -1;
    int16_t data[8192];
    for(int i=0;i<8192;i+=2){data[i]=16384;data[i+1]=-8192;}
    deliver(4096,0,0,data);
    return 4096;
}
__declspec(dllexport) void WINAPI StopHW(void){}
__declspec(dllexport) void WINAPI CloseHW(void){}
