<p align="center">
  <img src="build/appicon.png" width="112" alt="TelTun"/>
</p>

<h1 align="center">TelTun</h1>
<p align="center"><b>Share your Android phone's mobile internet with your computer, over USB or Wi-Fi.</b><br/>Windows · Linux<br/>
Made by Enes · English / Türkçe</p>

---

## English

TelTun turns a USB cable into a full-speed internet line from your Android phone to your Windows or Linux computer. It skips the phone's tethering mode entirely: a helper on the phone makes every connection itself, so the operator sees ordinary phone traffic and its tethering limits never kick in. Over USB there is no app to install on the phone and no drivers, just one program and one button. If you don't want a cable, the TelTun app on the phone does the same over Wi-Fi.

### Why not normal USB tethering?
Android already has USB tethering, but many operators limit it: they block it, slow it down, or give it a small separate quota. They can do this because in tethering mode the phone works as a router. It may switch to a special tethering APN, and the PC's packets pass through with the PC's own TTL, so the operator can tell they come from another device.

TelTun is built to get around these operator limits. It does not use tethering mode at all:
- A small helper on the phone opens every connection itself, as normal app traffic on the phone's normal mobile data.
- The packets are made by the phone's own network stack, so TTL and other traces look exactly like the phone's.
- No tethering APN and no hotspot quota are used. It works even when the operator has turned tethering off.

On a Redmi Note 13 Pro 5G this gave about **220 Mbps**, where a well-known "hide tethering" tool reached about 40 Mbps.

### Features
- One-click **Connect / Disconnect**
- **USB or Wi-Fi**: the same program does both, switch between them on the main screen
- Live **download / upload speed** with charts
- **Mobile hotspot** button: share the tunnel with other devices over Wi-Fi
- **Tray icon**, start at sign-in, auto reconnect
- **English and Turkish** interface
- A **How it works** page that explains every step — TelTun is made for learning

### First time setup
1. On the phone: **Settings → About phone →** tap **Build number** (or OS version) 7 times. Developer options are now on.
2. **Developer options → USB debugging** → on.
3. Plug in the cable. Unlock the phone and tap **Allow** on the USB debugging prompt (tick *Always allow*).
4. Open TelTun and press **Connect**.

### Without a cable (Wi-Fi)
1. Install `TelTun.apk` on the phone (Android 8 or newer) and allow the permission it asks for. Turn the phone's Wi-Fi on; it does not have to join a network.
2. Open TelTun on the phone and tap the big button. The phone opens its own Wi-Fi, on 5 GHz if it can, and shows an 8-digit code.
3. On the PC choose **Wi-Fi** in TelTun and type the code. The PC joins the phone's Wi-Fi and connects by itself. The code is remembered, so next time **Connect** is enough.

If the Wi-Fi drops for a moment, TelTun joins it again. While it is connected this way the PC's own Wi-Fi card is busy with the phone, so TelTun turns the PC's mobile hotspot off. On Android 9 and older the phone picks the Wi-Fi name and password itself: join that Wi-Fi by hand, then type the code.

### Download
Get the files from [Releases](https://github.com/justech0/TelTun/releases/latest).
- **Windows 10/11:** `TelTun.exe`. It asks for admin rights when it opens.
- **Android phone, only for Wi-Fi mode:** `TelTun.apk`
- **Ubuntu / Debian / Mint:** `sudo apt install ./teltun_*_amd64.deb`
- **Other Linux:** unpack `TelTun-*-linux-amd64.tar.gz` and run `sudo ./install.sh`. Needs webkit2gtk-4.1 and polkit.

On Linux, TelTun asks for your password each time it connects, to create the virtual network card. If the phone shows as *no USB permission*, install the Android udev rules (`android-sdk-platform-tools-common` on Ubuntu/Debian, `android-udev` on Arch) and plug the cable in again.

### How it works
```
PC apps ──► TelTun virtual card ──► USB link (adb) ──► helper on phone ──► mobile network
            (sing-box TUN)          one stream,         opens the real
                                    many connections    connections
```
- TelTun copies a tiny helper to the phone (`/data/local/tmp/teltun`) and starts it with `adb shell`. It listens only on the phone's own loopback (127.0.0.1).
- `adb forward` connects the PC to the helper through USB.
- **Why one stream?** adb carries about 300 Mbps in a single stream, but many adb streams at once stall each other. TelTun packs every connection into **one** stream with [yamux](https://github.com/hashicorp/yamux) multiplexing. Each connection inside is a small SOCKS5 session; UDP travels as *UDP-over-TCP*.
- On the PC, [sing-box](https://github.com/SagerNet/sing-box) creates a virtual network card named **TelTun** and sends all traffic (and DNS) into the link.
- Because the phone opens the real connections, the traffic leaves from the phone like normal phone traffic.
- When you disconnect or quit, the virtual card is removed and your normal network is back.

### Build from source
Needs Go 1.25+, Node.js and the Wails CLI:
```powershell
go install github.com/wailsapp/wails/v2/cmd/wails@latest
./build.ps1          # Windows, result: build/bin/TelTun.exe
./build.sh           # Linux (needs libgtk-3-dev, libwebkit2gtk-4.1-dev), result: build/bin/TelTun
```
The build scripts download Google's platform-tools (adb) for the target OS, cross-compile the phone helper for arm64 / arm / x86_64 and embed everything into a single binary. Pushing a `v*` tag builds Windows and Linux on GitHub Actions.

Project layout:
| Path | What |
|---|---|
| `cmd/teltun-phone` | Helper that runs on the phone (SOCKS5 + UDP-over-TCP inside yamux) |
| `internal/engine` | adb control, USB link, sing-box TUN |
| `internal/wifilink` | Wi-Fi mode on the PC: join the phone's Wi-Fi, find the app, open the link |
| `android`, `mobile` | The TelTun app on the phone (Wi-Fi mode) |
| `internal/hotspot` | Hotspot: Windows Mobile hotspot (WinRT), NetworkManager on Linux |
| `internal/autostart` | Start at sign-in: Task Scheduler, XDG autostart |
| `frontend` | Glass UI (HTML/CSS/JS), translations in `src/i18n.js` |
| `cmd/linktest` | Dev tool: test the phone link without touching routes |

### Notes
- Admin rights are needed to create the virtual network card. On Linux only a small helper runs as root (via pkexec); the window and adb stay as your user.
- Logs: `%LOCALAPPDATA%\TelTun\teltun.log` (or the Logs page).

---

## Türkçe

TelTun, USB kablosunu veya Wi-Fi'ı telefonundan Windows veya Linux bilgisayarına uzanan hızlı bir internet hattına çevirir. Telefonun tethering modunu kullanmaz. Operatör sıradan telefon trafiği görür, tethering sınırları hiç devreye girmez. USB ile telefona ekstra bir uygulama kurmana gerek yok. Kabloyla uğraşmak istemezsen telefondaki TelTun uygulaması aynı işi Wi-Fi ile yapar.

### Normal USB tethering'den farkı ne?
Android'de zaten USB tethering yani usb den internet paylaşımı mevcut. Fakat birçok operatör sınırlar koyuyor engelliyor, yavaşlatıyor ya da ayrı ve küçük bir kota veriyor.Çünkü tethering modunda telefon bir router gibi çalışır. Özel bir tethering APN'sine geçebilir, bilgisayarın paketleri de bilgisayarın kendi TTL değeriyle geçer. Operatör böylece trafiğin başka bir cihazdan geldiğini anlar.

**TelTun**, operatörün koyduğu bu sınırları aşmak için yapıldı. Tethering modunu hiç kullanmaz:
- Telefondaki küçük yardımcı her bağlantıyı kendisi açar. Bu, telefonun normal mobil verisinde normal uygulama trafiğidir.
- Paketleri telefonun kendi ağ katmanı üretir. TTL ve diğer izler tamamen telefonunki gibi görünür.
- Tethering APN'i ve etkin nokta kotası kullanılmaz. Operatör tethering'i kapatmış olsa bile çalışır.

Redmi Note 13 Pro 5G ile yaklaşık **220 Mbps** alındı. Bilinen bir "tethering gizleme" aracıyla aynı telefonda yaklaşık 40 Mbps alınıyordu.

### Özellikler
- Tek tıkla **Bağlan / Kes**
- **USB veya Wi-Fi**: ikisini de aynı program yapar, ana ekrandan geçersin
- Grafikli anlık **indirme / yükleme hızı**
- **Mobil etkin nokta** düğmesi: tüneli Wi-Fi ile başka cihazlarla paylaş
- **Sistem tepsisi**, oturum açınca başlat, kopunca yeniden bağlan
- **Türkçe ve İngilizce** arayüz
- Her adımı anlatan **Nasıl çalışır** sayfası — TelTun öğrenmek için yapıldı

### Kurulum
1. Telefonda: **Ayarlar → Telefon hakkında →** **Yapı numarası**'na (veya OS sürümü) 7 kez dokun. Geliştirici seçenekleri açılır.
2. **Geliştirici seçenekleri → USB hata ayıklama** → aç.
3. Kabloyu tak. Telefonun kilidini aç, USB hata ayıklama sorusunda **İzin ver**'e dokun (*Her zaman izin ver*'i işaretle).
4. TelTun'u aç ve **Bağlan**'a bas.

### Kablosuz (Wi-Fi)
1. Telefona `TelTun.apk`'yı kur (Android 8 veya üstü) ve istediği izni ver. Telefonun Wi-Fi'ı açık olsun, bir ağa bağlı olması gerekmez.
2. Telefonda TelTun'u aç ve büyük düğmeye dokun. Telefon kendi Wi-Fi'ını açar (yapabiliyorsa 5 GHz) ve 8 haneli bir kod gösterir.
3. Bilgisayarda TelTun'da **Wi-Fi**'ı seç ve kodu yaz. Bilgisayar telefonun Wi-Fi'ına kendisi katılır ve bağlanır. Kod hatırlanır, sonraki sefer **Bağlan** yeter.

Wi-Fi bir an koparsa TelTun kendisi yeniden katılır. Bu modda bilgisayarın Wi-Fi kartı telefona ayrıldığı için TelTun bilgisayarın mobil etkin noktasını kapatır. Android 9 ve öncesinde Wi-Fi adını ve şifresini telefon seçer: o Wi-Fi'a elle bağlan, sonra kodu yaz.

### İndirme
Dosyalar [Releases](https://github.com/justech0/TelTun/releases/latest) sayfasında.
- **Windows 10/11:** `TelTun.exe`. Açılırken yönetici izni ister.
- **Android telefon, sadece Wi-Fi modu için:** `TelTun.apk`
- **Ubuntu / Debian / Mint:** `sudo apt install ./teltun_*_amd64.deb`
- **Diğer Linux:** `TelTun-*-linux-amd64.tar.gz` dosyasını aç ve `sudo ./install.sh` çalıştır. webkit2gtk-4.1 ve polkit gerekir.

Linux'ta TelTun her bağlanışta sanal ağ kartını kurmak için şifreni sorar. Telefon *USB izni yok* olarak görünürse Android udev kurallarını kur (Ubuntu/Debian'da `android-sdk-platform-tools-common`, Arch'ta `android-udev`) ve kabloyu yeniden tak.

### Nasıl çalışır
- TelTun telefona küçük bir yardımcı kopyalar (`/data/local/tmp/teltun`) ve `adb shell` ile başlatır. Yardımcı sadece telefonun kendi içini 127.0.0.1 dinler.
- `adb forward`, bilgisayarı USB üzerinden yardımcıya bağlar.
- **Neden tek akış?** adb tek akışta yaklaşık 300 Mbps taşır, ama aynı anda çok akış açılınca birbirini kilitler. TelTun bütün bağlantıları [yamux](https://github.com/hashicorp/yamux) ile **tek** akışın içine koyar. İçerdeki her bağlantı küçük bir SOCKS5 oturumudur; UDP, *UDP-over-TCP* olarak taşınır.
- Bilgisayarda [sing-box](https://github.com/SagerNet/sing-box), **TelTun** adlı sanal ağ kartı kurar ve tüm trafiği (DNS dahil) hatta yollar.
- Gerçek bağlantıları telefon açtığı için trafik telefondan normal telefon trafiği gibi çıkar.
- Kesince ya da kapatınca sanal kart silinir, normal internet geri gelir.

### Kaynaktan derleme
Go 1.25+, Node.js ve Wails CLI gerekir. Windows'ta `./build.ps1`, Linux'ta `./build.sh` çalıştır, sonuç `build/bin` klasöründe.

### Notlar
- Sanal ağ kartı için yönetici izni gerekir. Linux'ta sadece küçük bir yardımcı root olarak çalışır (pkexec ile); pencere ve adb senin kullanıcınla kalır.
- Kayıtlar: `%LOCALAPPDATA%\TelTun\teltun.log` (veya Kayıtlar sayfası).

---

## Contact / İletişim
[iletisim@enestunc.com.tr](mailto:iletisim@enestunc.com.tr)

## License / Lisans
GPL-3.0 — see [LICENSE](LICENSE). Uses sing-box (GPL-3.0), yamux (MPL-2.0), Wails (MIT), fyne systray (Apache-2.0) and Android platform-tools (Apache-2.0, see `assets/adb/NOTICE.txt`).

<p align="center"><sub>Made by Enes</sub></p>
