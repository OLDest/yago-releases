package com.yago.mobile;

// Run on the build JDK against the compiled Android classes. No Android runtime or network required.
public final class BrowserAuthorizationTest {
    public static void main(String[] args) {
        String value = "a".repeat(43);
        String url = "https://login.mts.ru/example/authorize?client_id=synthetic&code_challenge=" + value
                + "&code_challenge_method=S256&redirect_uri=http%3A%2F%2F127.0.0.1%3A55123%2Foauth2%2Fmts%2Fcallback"
                + "&response_type=code&scope=test+scope&state=" + value;
        String[] allowed = {
                "https://ya.ru/device", "https://github.com/login/device"
        };
        // The MTS OAuth authorize URLs are no longer opened externally:
        // MTS sign-in happens in the private MtsAuthActivity WebView.
        String[] rejected = {
                null, "", "https://music.mts.ru", "https://music.mts.ru/", "https://music.mts.ru/?token=x", "https://music.mts.ru/artist/1/albums/22/333",
                "https://music.mts.ru.evil/", "http://music.mts.ru/", url, url.replace("login.", "id."), url.replace("login.", "music."),
                url.replace("login.mts.ru", "login.mts.ru@evil.org"),
                url.replace("127.0.0.1", "127.0.0.2"), url.replace("https:", "http:"), url.replace("S256", "plain"),
                url.replace("state=", "x="), url.replace("response_type=code", "response_type=token"),
                url.replace("example", ".."), url + "#x", url + "&extra=1",
                url.replace("login.mts.ru", "login.mts.ru.evil"), url.replace("login.mts.ru", "evil.org@login.mts.ru")
        };
        for (String s : allowed) if (!Bridge.BrowserLinks.allowed(s)) throw new AssertionError(s);
        for (String s : rejected) if (Bridge.BrowserLinks.allowed(s)) throw new AssertionError(s);
        System.out.println("Passed " + (allowed.length + rejected.length) + " Android external login checks");
    }
}
