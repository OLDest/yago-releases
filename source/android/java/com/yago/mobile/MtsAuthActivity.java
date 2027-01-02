package com.yago.mobile;

import android.app.Activity;
import android.content.*;
import android.net.Uri;
import android.os.*;
import android.webkit.*;
import android.widget.*;
import androidx.webkit.Navigation;
import androidx.webkit.NavigationListener;
import androidx.webkit.WebViewCompat;
import androidx.webkit.WebViewFeature;
import org.json.*;

/** Only login uses WebView. Its private process exits after the last login closes. */
public final class MtsAuthActivity extends Activity {
    private static int instances;
    private static boolean webInitialized;
    private String id;
    private WebView web;
    private TextView diagnostics;
    private String engine="", resourceError="", documentState="", navigation="";
    private int generation;
    private boolean frameReady;
    private boolean scriptError, committed;
    private String response=" · HTTP недоступен";
    private boolean nativeStatus;

    /** Observe actual top-level navigation results even when the page has no JavaScript. */
    private void observeResponse(){
        try{
            if(!WebViewFeature.isFeatureSupported(WebViewFeature.NAVIGATION_LISTENER))return;
            WebViewCompat.addNavigationListener(web,new NavigationListener(){
                private Navigation current;
                private int redirects;
                /** Track only the latest document, ignoring fragment changes. */
                @Override public void onNavigationStarted(Navigation n){
                    if(n.isSameDocument())return;
                    current=n;redirects=0;response=" · запрос";showDiagnostics();
                }
                /** Count redirects without retaining private addresses. */
                @Override public void onNavigationRedirected(Navigation n){
                    if(n==current){redirects++;response=" · переходов "+redirects;showDiagnostics();}
                }
                /** Display the final HTTP status without accessing response headers or content. */
                @Override public void onNavigationCompleted(Navigation n){
                    if(web==null||n!=current)return;
                    current=null;
                    int code=n.getStatusCode();
                    response=(code>0?" · HTTP "+code:" · нет HTTP-кода")+" · переходов "+redirects
                        +(n.didCommitErrorPage()?" · ошибка WebView":n.didCommit()?" · документ принят":" · без документа");
                    showDiagnostics();
                }
            });
            nativeStatus=true;response=" · ожидание запроса";
        }catch(RuntimeException|LinkageError unsupported){
            nativeStatus=false;
        }
    }

    /** Report rendering state without recording URLs, console text or account data. */
    private void showDiagnostics(){
        if(web==null||diagnostics==null)return;
        diagnostics.setText("WebView "+engine+" · "+web.getProgress()+"% · "+web.getWidth()+"×"+web.getHeight()
            +(committed?" · страница получена":"")+(scriptError?" · ошибка JS":"")+resourceError+navigation
            +response+(frameReady?" · кадр готов":" · ожидание кадра")+documentState);
    }

    /** Check page readiness using only numeric measurements, without reading form data. */
    private void inspectPage(final int page){
        if(web==null||isFinishing()||generation!=page)return;
        documentState=" · ожидание JS";
        showDiagnostics();
        web.evaluateJavascript("(function(){var b=document.body,n=performance.getEntriesByType('navigation')[0];"+
            "return [n&&n.responseStatus||0,b?b.childElementCount:-1,document.scripts.length,b?b.scrollHeight:0]})()",
            new ValueCallback<String>(){
                /** Accept only the four counters from the current document. */
                @Override public void onReceiveValue(String value){
                    if(web==null||generation!=page||isFinishing())return;
                    documentState=" · нет данных JS";
                    try{
                        JSONArray a=new JSONArray(value==null?"":value);
                        int code=a.getInt(0);
                        if(!nativeStatus&&code>0)response=" · HTTP "+code;
                        documentState=" · DOM "+a.getInt(1)
                            +" · скрипты "+a.getInt(2)+" · высота "+a.getInt(3);
                        if(a.getInt(1)==0&&a.getInt(2)==0)documentState+=" · пустая страница";
                    }catch(JSONException ignored){}
                    showDiagnostics();
                }
            });
    }
    private boolean sent;
    private BroadcastReceiver cancelReceiver;
    private final Handler main=new Handler(Looper.getMainLooper());
    private static final String TOKEN=
        "(function(){if(location.origin!=='https://music.mts.ru')return '';"+
        "var t='';try{t=localStorage.getItem('ya_token')||'';}catch(e){}"+
        "if(!t||t.length>8192||/[\\r\\n\\x00]/.test(t))return '';"+
        "return t;})()";
    private final Runnable poll=new Runnable(){@Override public void run(){
        if(web==null||isFinishing())return;
        Uri page=Uri.parse(web.getUrl()==null?"":web.getUrl());
        if("https".equals(page.getScheme())&&"music.mts.ru".equals(page.getHost())){
            web.evaluateJavascript(TOKEN,new ValueCallback<String>(){@Override public void onReceiveValue(String value){
                if(web==null||isFinishing())return;
                Uri current=Uri.parse(web.getUrl()==null?"":web.getUrl());
                if(!"https".equals(current.getScheme())||!"music.mts.ru".equals(current.getHost()))return;
                try{
                    Object decoded=new JSONTokener(value).nextValue();if(!(decoded instanceof String))return;
                    String token=(String)decoded;
                    if(token.isEmpty()||token.length()>8192)return;
                    JSONObject body=new JSONObject();body.put("token",token);complete(body.toString());
                }catch(Exception ignored){}
            }});
        }
        main.postDelayed(this,1500);
    }};
    @Override public void onCreate(Bundle state){
        super.onCreate(state);instances++;id=getIntent().getStringExtra("id");
        if(id==null||id.length()>100){finish();return;}
        cancelReceiver=new BroadcastReceiver(){@Override public void onReceive(Context c,Intent i){if(id.equals(i.getStringExtra("id")))finish();}};
        MtsAuthBridge.register(this,cancelReceiver,MtsAuthBridge.CANCEL);
        if(!webInitialized){if(Build.VERSION.SDK_INT>=28)WebView.setDataDirectorySuffix("mts-auth");webInitialized=true;}
        LinearLayout root=new LinearLayout(this);root.setOrientation(LinearLayout.VERTICAL);
        Button close=new Button(this);close.setText("Закрыть вход в МТС Музыку");close.setOnClickListener(new android.view.View.OnClickListener(){@Override public void onClick(android.view.View v){finish();}});root.addView(close);
        final TextView notice=new TextView(this);
        notice.setText("YaGo — неофициальный клиент, не связанный с МТС Музыкой.\n\nПосле входа YaGo получит токен вашего аккаунта для воспроизведения музыки и доступа к вашей библиотеке. Токен хранится зашифрованным на устройстве и используется для запросов к МТС Музыке.\n\nВход откроется на сайте music.mts.ru. Адрес сайта будет виден над страницей. Подключение можно удалить в «Профилях».");
        int padding=(int)(16*getResources().getDisplayMetrics().density);notice.setPadding(padding,padding,padding,padding);
        root.addView(notice);
        final Button consent=new Button(this);consent.setText("Продолжить вход в МТС Музыку");root.addView(consent);setContentView(root);
        consent.setOnClickListener(new android.view.View.OnClickListener(){@Override public void onClick(android.view.View v){
            consent.setEnabled(false);root.removeView(notice);root.removeView(consent);beginLogin(root);
        }});
        main.postDelayed(new Runnable(){@Override public void run(){finish();}},10*60*1000);
    }
    /** Keep the login page attached to the existing screen during redirects. */
    private void beginLogin(LinearLayout root){
        final TextView origin=new TextView(this);origin.setText("Сайт входа: https://music.mts.ru");root.addView(origin);
        final String home="https://music.mts.ru/";
        final LinearLayout actions=new LinearLayout(this);
        final Button retry=new Button(this);retry.setText("По ссылке");
        final Button browser=new Button(this);browser.setText("Открыть в браузере");
        actions.addView(retry);actions.addView(browser);root.addView(actions);
        final TextView status=new TextView(this);status.setText("Загрузка…");root.addView(status);
        diagnostics=new TextView(this);root.addView(diagnostics);
        final CheckBox software=new CheckBox(this);software.setText("Отрисовка без GPU");root.addView(software);
        // Only open the public homepage. The external browser has a separate session.
        browser.setOnClickListener(new android.view.View.OnClickListener(){
            /** Launch a normal browser without sharing login state. */
            @Override public void onClick(android.view.View v){
            try{
                startActivity(new Intent(Intent.ACTION_VIEW,Uri.parse(home)).addCategory(Intent.CATEGORY_BROWSABLE));
                status.setText("Вход в браузере не переносится в YaGo. Для подключения нажмите «По ссылке».");
            }catch(ActivityNotFoundException e){status.setText("Нет браузера для открытия сайта.");}
            }
        });
        WebView.setWebContentsDebuggingEnabled(false);
        web=new WebView(this);WebSettings settings=web.getSettings();settings.setJavaScriptEnabled(true);settings.setDomStorageEnabled(true);
        settings.setUseWideViewPort(true);settings.setLoadWithOverviewMode(true);
        android.content.pm.PackageInfo provider=WebView.getCurrentWebViewPackage();
        if(provider!=null)engine=provider.versionName;
        software.setOnCheckedChangeListener(new CompoundButton.OnCheckedChangeListener(){
            /** Redraw the current page without restarting the login session. */
            @Override public void onCheckedChanged(CompoundButton button,boolean checked){
                web.setLayerType(checked?android.view.View.LAYER_TYPE_SOFTWARE:android.view.View.LAYER_TYPE_NONE,null);
                web.invalidate();
            }
        });
        web.setWebChromeClient(new WebChromeClient(){
            /** Display only the presence of a JavaScript error. */
            @Override public boolean onConsoleMessage(ConsoleMessage message){
                if(message.messageLevel()==ConsoleMessage.MessageLevel.ERROR){scriptError=true;showDiagnostics();}
                return true;
            }
            /** Show loading progress even when the page has no visible content. */
            @Override public void onProgressChanged(WebView view,int progress){showDiagnostics();}
        });
        // Offer a user-initiated navigation in the same WebView if the initial page stays blank.
        retry.setOnClickListener(new android.view.View.OnClickListener(){
            /** Use a local page with no privileges or access to the music origin. */
            @Override public void onClick(android.view.View v){
                web.stopLoading();
                web.loadDataWithBaseURL(null,"<meta charset=utf-8><meta name=viewport content='width=device-width'>"
                    +"<body style='background:white;padding:20px;font-size:22px'><a rel=noreferrer href='https://music.mts.ru/'>Открыть МТС Музыку в YaGo</a></body>",
                    "text/html","UTF-8",null);
            }
        });
        settings.setAllowFileAccess(false);settings.setAllowContentAccess(false);settings.setMixedContentMode(WebSettings.MIXED_CONTENT_NEVER_ALLOW);
        CookieManager.getInstance().setAcceptCookie(true);CookieManager.getInstance().setAcceptThirdPartyCookies(web,true);
        web.setWebViewClient(new WebViewClient(){
            /** Make blocked main-frame redirects visible without exposing their destination. */
            @Override public boolean shouldOverrideUrlLoading(WebView view,WebResourceRequest r){
                Uri u=r.getUrl();
                boolean block=!"https".equals(u.getScheme())||u.getHost()==null||u.getUserInfo()!=null||(u.getPort()!=-1&&u.getPort()!=443);
                if(block&&r.isForMainFrame()){
                    navigation=" · переход заблокирован";showDiagnostics();
                }
                return block;
            }
            private boolean failed;
            /** Show the current host without exposing parameters from redirects. */
            @Override public void onPageStarted(WebView view,String url,android.graphics.Bitmap favicon){
                generation++;frameReady=false;documentState="";navigation="";
                failed=false;scriptError=false;committed=false;resourceError="";status.setText("Загрузка…");
                main.removeCallbacks(poll);
                Uri u=Uri.parse(url);origin.setText("https".equals(u.getScheme())?"Сайт входа: https://"+u.getHost():"Локальная страница YaGo");
            }
            /** Distinguish a committed document from a stalled navigation. */
            @Override public void onPageCommitVisible(WebView view,String url){
                committed=true;showDiagnostics();
                main.removeCallbacks(poll);
                if(!failed&&url.startsWith(home))main.post(poll);
            }
            /** Preserve any main page error after WebView finishes its error document. */
            @Override public void onPageFinished(WebView view,String url){
                if(!failed)status.setText("");
                if(!url.startsWith("https://"))return;
                final int page=generation;
                view.postVisualStateCallback(page,new WebView.VisualStateCallback(){
                    /** Confirm the renderer has prepared the document for the next draw. */
                    @Override public void onComplete(long id){
                        if(web==null||id!=generation||isFinishing())return;
                        frameReady=true;web.invalidate();showDiagnostics();
                    }
                });
                main.postDelayed(new Runnable(){
                    /** Allow the site's initial scripts to build the page before measuring it. */
                    @Override public void run(){inspectPage(page);}
                },3000);
            }
            /** Keep the first resource error separate from navigation errors. */
            @Override public void onReceivedError(WebView view,WebResourceRequest request,WebResourceError error){
                if(!request.isForMainFrame()){
                    if(resourceError.isEmpty()){resourceError=" · ресурс: "+error.getErrorCode();showDiagnostics();}
                    return;
                }
                failed=true;status.setText("Сайт не открылся. Код WebView: "+error.getErrorCode());
            }
            /** Report server errors without displaying private response data. */
            @Override public void onReceivedHttpError(WebView view,WebResourceRequest request,WebResourceResponse response){
                if(!request.isForMainFrame()){
                    if(resourceError.isEmpty()){resourceError=" · ресурс HTTP "+response.getStatusCode();showDiagnostics();}
                    return;
                }
                failed=true;status.setText("Сайт вернул ошибку HTTP "+response.getStatusCode());
            }
        });
        observeResponse();
        web.addOnLayoutChangeListener(new android.view.View.OnLayoutChangeListener(){
            /** Start only after Android assigns the browser a nonempty viewport. */
            @Override public void onLayoutChange(android.view.View v,int l,int t,int r,int b,int ol,int ot,int or,int ob){
                if(web==null||isFinishing()||r<=l||b<=t)return;
                v.removeOnLayoutChangeListener(this);
                web.loadUrl(home);
            }
        });
        root.addView(web,new LinearLayout.LayoutParams(-1,0,1));
    }
    private void complete(String body){if(sent)return;sent=true;
        sendBroadcast(new Intent(MtsAuthBridge.RESULT).setPackage(getPackageName()).putExtra("id",id).putExtra("result",body),MtsAuthBridge.PERMISSION);finish();
    }
    @Override public void onBackPressed(){if(web!=null&&web.canGoBack())web.goBack();else finish();}
    @Override public void onDestroy(){
        main.removeCallbacksAndMessages(null);
        if(!sent&&id!=null)complete("{\"error\":\"cancelled\"}");
        if(cancelReceiver!=null)unregisterReceiver(cancelReceiver);
        if(web!=null){web.stopLoading();web.loadUrl("about:blank");web.clearHistory();web.clearCache(true);web.removeAllViews();web.destroy();web=null;}
        instances--;super.onDestroy();
        if(instances==0){CookieManager.getInstance().removeAllCookies(null);WebStorage.getInstance().deleteAllData();
            new Handler(Looper.getMainLooper()).postDelayed(new Runnable(){@Override public void run(){if(instances==0)android.os.Process.killProcess(android.os.Process.myPid());}},500);}
    }
}
