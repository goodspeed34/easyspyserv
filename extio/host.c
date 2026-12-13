/* SPDX-License-Identifier: GPL-3.0-only
 * Isolated Windows ExtIO host. stdin EOF requests shutdown. stdout is CF32.
 */
#define WIN32_LEAN_AND_MEAN
#include <windows.h>
#include <stdint.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>

typedef int (__cdecl *callback)(int,int,float,void *);
typedef unsigned char (WINAPI *init_fn)(char *,char *,int *);
typedef void (WINAPI *register_fn)(callback);
typedef unsigned char (WINAPI *open_fn)(void);
typedef long (WINAPI *rate_fn)(void);
typedef int (WINAPI *start_fn)(long);
typedef void (WINAPI *stop_fn)(void);
typedef int (WINAPI *rates_fn)(int,double *);
typedef int (WINAPI *select_fn)(int);

static HANDLE output, quit;
static int type;
static volatile LONG started;
static CRITICAL_SECTION lock;

static int __cdecl receive(int count,int status,float offset,void *data){
    (void)offset;
    if(count < 0){
        if(status==108 || (InterlockedCompareExchange(&started,0,0) &&
            (status==100 || (status>=126 && status<=130)))) SetEvent(quit);
        return 0;
    }
    if(!data || count<=0 || count>16777216) return 0;
    const uint8_t *p=data;
    EnterCriticalSection(&lock);
    while(count>0 && WaitForSingleObject(quit,0)==WAIT_TIMEOUT){
        float block[2048];
        int n=count>1024 ? 1024 : count;
        for(int i=0;i<2*n;i++){
            int16_t s; int32_t v;
            switch(type){
            case 3: memcpy(&s,p,2); p+=2; block[i]=s/32768.f; break;
            case 5: v=0; memcpy((uint8_t *)&v+1,p,3); p+=3; block[i]=v/2147483648.f; break;
            case 6: memcpy(&v,p,4); p+=4; block[i]=v/2147483648.f; break;
            case 7: memcpy(&block[i],p,4); p+=4; break;
            case 9: block[i]=(*p++-128)/128.f; break;
            default: block[i]=(int8_t)*p++/128.f; break;
            }
        }
        DWORD wrote;
        if(!WriteFile(output,block,n*8,&wrote,NULL) || wrote!=(DWORD)n*8) SetEvent(quit);
        count-=n;
    }
    LeaveCriticalSection(&lock);
    return 0;
}
static DWORD WINAPI monitor(void *unused){
    (void)unused;
    char c; DWORD n;
    ReadFile(GetStdHandle(STD_INPUT_HANDLE),&c,1,&n,NULL);
    SetEvent(quit);
    return 0;
}
static FARPROC resolve(HMODULE h,const char *name,int bytes){
    FARPROC p=GetProcAddress(h,name);
    if(!p){
        char decorated[128];
        snprintf(decorated,sizeof decorated,"_%s@%d",name,bytes);
        p=GetProcAddress(h,decorated);
        if(!p) p=GetProcAddress(h,decorated+1);
    }
    return p;
}
#define PROC(T,N,B) T N=(T)(void *)resolve(h,#N,B)
int wmain(int argc,wchar_t **argv){
    if(argc!=4){fprintf(stderr,"Usage: easyspyserv-extio DLL CENTER_HZ RATE_HZ\n");return 2;}
    long center=wcstol(argv[2],NULL,10), rate=wcstol(argv[3],NULL,10);
    if(center<0 || rate<=0) return 2;
    output=GetStdHandle(STD_OUTPUT_HANDLE);
    SetStdHandle(STD_OUTPUT_HANDLE,GetStdHandle(STD_ERROR_HANDLE));
    quit=CreateEventW(NULL,TRUE,FALSE,NULL);
    InitializeCriticalSection(&lock);
    if(!quit || !CreateThread(NULL,0,monitor,NULL,0,NULL)) return 1;
    HMODULE h=LoadLibraryExW(argv[1],NULL,LOAD_WITH_ALTERED_SEARCH_PATH);
    if(!h){fprintf(stderr,"ExtIO DLL load failed (%lu), check architecture and dependencies\n",GetLastError());return 1;}
    PROC(init_fn,InitHW,12); PROC(register_fn,SetCallback,4);
    PROC(open_fn,OpenHW,0); PROC(start_fn,StartHW,4);
    PROC(rate_fn,GetHWSR,0); PROC(stop_fn,StopHW,0); PROC(stop_fn,CloseHW,0);
    PROC(rates_fn,ExtIoGetSrates,8); PROC(select_fn,ExtIoSetSrate,4);
    if(!InitHW||!SetCallback||!OpenHW||!StartHW||!GetHWSR||!StopHW||!CloseHW){
        fprintf(stderr,"Missing mandatory ExtIO exports\n");return 1;
    }
    char name[256]={0}, model[256]={0};
    if(!InitHW(name,model,&type)){fprintf(stderr,"InitHW failed\n");return 1;}
    if(type!=3 && type!=5 && type!=6 && type!=7 && type!=9 && type!=10){
        fprintf(stderr,"Unsupported ExtIO sample type %d\n",type);return 1;
    }
    SetCallback(receive);
    if(!OpenHW()){fprintf(stderr,"OpenHW failed\n");return 1;}
    if(GetHWSR()!=rate && ExtIoGetSrates && ExtIoSetSrate){
        for(int i=0;i<1024;i++){
            double hz=0;
            if(ExtIoGetSrates(i,&hz)!=0) break;
            if(hz==rate){ExtIoSetSrate(i);break;}
        }
    }
    if(GetHWSR()!=rate){
        fprintf(stderr,"ExtIO rate %ld does not match requested %ld\n",GetHWSR(),rate);
        CloseHW();return 1;
    }
    if(StartHW(center)<0){fprintf(stderr,"StartHW failed\n");CloseHW();return 1;}
    InterlockedExchange(&started,1);
    while(MsgWaitForMultipleObjects(1,&quit,FALSE,INFINITE,QS_ALLINPUT)==WAIT_OBJECT_0+1){
        MSG msg;
        while(PeekMessageW(&msg,NULL,0,0,PM_REMOVE)){
            if(msg.message==WM_QUIT) SetEvent(quit);
            TranslateMessage(&msg);DispatchMessageW(&msg);
        }
    }
    StopHW();CloseHW();
    return 0;
}
