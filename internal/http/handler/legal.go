package handler

import (
	"bytes"
	_ "embed"
	"fmt"
	"html/template"
	"net/http"
	"strings"
)

//go:embed templates/privacy_policy.html
var privacyPolicyTemplateRaw string

var privacyPolicyTemplate = template.Must(template.New("privacy_policy").Parse(privacyPolicyTemplateRaw))

const (
	defaultSupportEmail = "support@maven.org.kz"
	policyEffectiveRU   = "18 декабря 2026 г."
	policyEffectiveEN   = "December 18, 2026"
	policyEffectiveKK   = "2026 жылғы 18 желтоқсан"
	policyYear          = "2026"
)

type policyItem struct {
	Strong string
	Text   string
}

type policySection struct {
	Heading    string
	Paragraphs []string
	Items      []policyItem
	Highlight  string
}

type privacyPageData struct {
	Lang           string
	Badge          string
	PageTitle      string
	EffectiveLabel string
	EffectiveDate  string
	Lead           string
	Sections       []policySection
	ContactHeading string
	ContactText    string
	SupportEmail   string
	Year           string
	FooterNote     string
}

// LegalHandler serves public legal documents such as the Privacy Policy.
type LegalHandler struct {
	supportEmail     string
	inactiveUserDays int
}

func NewLegalHandler(supportEmail string, inactiveUserDays int) *LegalHandler {
	email := strings.TrimSpace(supportEmail)
	if email == "" {
		email = defaultSupportEmail
	}
	if inactiveUserDays <= 0 {
		inactiveUserDays = 90
	}
	return &LegalHandler{
		supportEmail:     email,
		inactiveUserDays: inactiveUserDays,
	}
}

func (h *LegalHandler) PrivacyPolicy(w http.ResponseWriter, r *http.Request) {
	lang := resolvePolicyLang(r)
	data := h.buildPrivacyData(lang)

	var buf bytes.Buffer
	if err := privacyPolicyTemplate.Execute(&buf, data); err != nil {
		http.Error(w, "failed to render privacy policy", http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "public, max-age=3600")
	w.Header().Set("Vary", "Accept-Language")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(buf.Bytes())
}

func resolvePolicyLang(r *http.Request) string {
	if q := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("lang"))); q != "" {
		switch q {
		case "ru", "en", "kk":
			return q
		}
	}

	accept := strings.ToLower(r.Header.Get("Accept-Language"))
	for _, part := range strings.Split(accept, ",") {
		tag := strings.TrimSpace(strings.SplitN(part, ";", 2)[0])
		switch {
		case strings.HasPrefix(tag, "ru"):
			return "ru"
		case strings.HasPrefix(tag, "kk"), strings.HasPrefix(tag, "kz"):
			return "kk"
		case strings.HasPrefix(tag, "en"):
			return "en"
		}
	}
	return "ru"
}

func (h *LegalHandler) buildPrivacyData(lang string) privacyPageData {
	switch lang {
	case "en":
		return h.privacyDataEN()
	case "kk":
		return h.privacyDataKK()
	default:
		return h.privacyDataRU()
	}
}

func (h *LegalHandler) privacyDataRU() privacyPageData {
	return privacyPageData{
		Lang:           "ru",
		Badge:          "Приватность и защита данных",
		PageTitle:      "Политика конфиденциальности",
		EffectiveLabel: "Дата вступления в силу",
		EffectiveDate:  policyEffectiveRU,
		Lead:           "Приложение Nuri создано как личное пространство для пары. Мы собираем только минимальный объём данных, необходимый для обмена моментами, виджетов и уведомлений, не используем рекламные трекеры и никогда не продаём ваши данные.",
		Sections: []policySection{
			{
				Heading:    "1. Какие данные мы собираем",
				Paragraphs: []string{"Nuri работает без регистрации по электронной почте, номеру телефона или паролю. При первом запуске создаётся анонимный аккаунт устройства со случайно сгенерированным токеном (на сервере хранится только его криптографический хэш)."},
				Items: []policyItem{
					{Strong: "Данные профиля:", Text: "выбранное вами отображаемое имя, необязательный аватар и часовой пояс устройства (для точного подсчёта серии дней)."},
					{Strong: "Данные пары:", Text: "временный 8-символьный код приглашения для соединения с партнёром и необязательная дата начала отношений."},
					{Strong: "Контент моментов:", Text: "фотографии, рисунки, короткие записки, эмодзи-реакции и статусы настроения, которыми вы делитесь исключительно со своим партнёром."},
					{Strong: "Технические данные:", Text: "платформа устройства (iOS или Android), токен push-уведомлений (FCM/APNs) и стандартные серверные журналы (IP-адрес и время запроса) для защиты от злоупотреблений и стабильной работы сервиса."},
				},
			},
			{
				Heading:    "2. Какие данные мы НЕ собираем",
				Paragraphs: []string{"Мы принципиально не запрашиваем и не собираем:"},
				Items: []policyItem{
					{Text: "адреса электронной почты, номера телефонов, адресную книгу и контакты;"},
					{Text: "точные данные геолокации (GPS) — EXIF и GPS-метаданные автоматически удаляются из всех загружаемых изображений на сервере;"},
					{Text: "рекламные идентификаторы (IDFA / AAID), данные сторонних рекламных сетей и трекеры межприложенческого отслеживания."},
				},
			},
			{
				Heading:    "3. Как мы используем данные",
				Paragraphs: []string{"Собранные данные используются исключительно для работы функций приложения:"},
				Items: []policyItem{
					{Text: "установления приватной связи между двумя пользователями (парой);"},
					{Text: "доставки фото, рисунков, записок, реакций и настроения вашему партнёру в реальном времени и на виджет домашнего экрана;"},
					{Text: "отправки push-уведомлений и фонового обновления виджета;"},
					{Text: "предотвращения спама, ограничения частоты запросов и обеспечения безопасности сервиса."},
				},
			},
			{
				Heading: "4. Разрешения устройства",
				Items: []policyItem{
					{Strong: "Камера:", Text: "используется только в момент съёмки фото для отправки партнёру."},
					{Strong: "Фото и галерея:", Text: "используется только для выбора изображения для момента или аватара профиля."},
					{Strong: "Уведомления:", Text: "необязательное разрешение для получения оповещений о новых моментах и обновления виджета."},
				},
			},
			{
				Heading: "5. Защита и шифрование данных",
				Items: []policyItem{
					{Strong: "Шифрование при передаче:", Text: "весь обмен данными между приложением и сервером защищён протоколом HTTPS/TLS."},
					{Strong: "Шифрование медиа при хранении:", Text: "фотографии, рисунки и аватары шифруются на диске алгоритмом AES-256-GCM и выдаются только по временным HMAC-подписанным ссылкам с ограниченным сроком действия."},
					{Strong: "Удаление метаданных:", Text: "при загрузке изображения перекодируются на сервере с полным удалением EXIF-тегов и GPS-координат."},
					{Strong: "Приватные push-уведомления:", Text: "тексты записок, статусы настроения и подписанные ссылки на фотографии не передаются в открытом виде через сторонние push-шлюзы."},
				},
			},
			{
				Heading:    "6. Передача данных третьим лицам",
				Paragraphs: []string{"Мы не продаём, не сдаём в аренду и не передаём ваши персональные данные рекламодателям или брокерам данных. Для доставки уведомлений на устройства используются только системные сервисы:"},
				Items: []policyItem{
					{Strong: "Google Firebase Cloud Messaging (FCM)", Text: "и Apple Push Notification service (APNs) — исключительно для доставки push-уведомлений и сигналов обновления виджета."},
				},
			},
			{
				Heading: "7. Хранение и удаление данных",
				Items: []policyItem{
					{Strong: "Обновление моментов:", Text: "отправка нового момента заменяет предыдущий, а старые файлы изображений удаляются с сервера."},
					{Strong: "Разрыв пары:", Text: "при завершении связи все общие моменты, реакции, настроения и связанные медиафайлы немедленно удаляются."},
					{Strong: "Автоматическая очистка:", Text: fmt.Sprintf("неактивные аккаунты без пары автоматически удаляются через %d дней неактивности; истёкшие запросы на соединение удаляются через 24 часа.", h.inactiveUserDays)},
				},
				Highlight: "Удалить аккаунт можно в любой момент прямо в приложении: «Профиль → Редактировать профиль → Удалить аккаунт». Все ваши данные профиля, аватар, моменты, реакции, настроения и зашифрованные файлы немедленно и безвозвратно удаляются с наших серверов.",
			},
			{
				Heading:    "8. Возрастные ограничения",
				Paragraphs: []string{"Приложение Nuri не предназначено для детей младше 13 лет (либо минимального возраста цифрового согласия в вашей стране). Мы сознательно не собираем данные детей. Если вы считаете, что ребёнок предоставил нам данные, свяжитесь с нами для немедленного удаления."},
			},
			{
				Heading:    "9. Ваши права и изменения политики",
				Paragraphs: []string{"Вы вправе в любой момент изменить имя, аватар, настройки уведомлений, отозвать разрешения в настройках ОС или полностью удалить аккаунт и все данные внутри приложения.", "Мы можем периодически обновлять настоящую Политику конфиденциальности. Актуальная версия всегда доступна на этой странице с указанием даты вступления в силу."},
			},
		},
		ContactHeading: "10. Контакты",
		ContactText:    "Если у вас есть вопросы о конфиденциальности или запросы по удалению данных, напишите нам на",
		SupportEmail:   h.supportEmail,
		Year:           policyYear,
		FooterNote:     "Политика конфиденциальности",
	}
}

func (h *LegalHandler) privacyDataEN() privacyPageData {
	return privacyPageData{
		Lang:           "en",
		Badge:          "Privacy & Data Protection",
		PageTitle:      "Privacy Policy",
		EffectiveLabel: "Effective date",
		EffectiveDate:  policyEffectiveEN,
		Lead:           "Nuri is designed as a private space for couples. We collect only the minimum data required to share moments, update home screen widgets, and deliver notifications. We do not use advertising SDKs, cross-app tracking, or sell your personal data.",
		Sections: []policySection{
			{
				Heading:    "1. Information We Collect",
				Paragraphs: []string{"Nuri does not require an email address, phone number, or password. On first launch, the app creates an anonymous device-bound account using a randomly generated cryptographic token (only its hash is stored on our servers)."},
				Items: []policyItem{
					{Strong: "Profile information:", Text: "your chosen display name, optional profile avatar, and device timezone (used solely to calculate your daily streak accurately)."},
					{Strong: "Pairing data:", Text: "a temporary 8-character invite code used to connect with one partner and an optional relationship start date."},
					{Strong: "Shared moments:", Text: "photos, hand-drawn sketches, short text notes, emoji reactions, and mood statuses shared exclusively with your paired partner."},
					{Strong: "Technical data:", Text: "device platform (iOS or Android), push notification token (FCM/APNs), and standard server access logs (IP address and timestamps) used strictly for rate limiting, abuse prevention, and service reliability."},
				},
			},
			{
				Heading:    "2. Information We Do NOT Collect",
				Paragraphs: []string{"We intentionally do not request or collect:"},
				Items: []policyItem{
					{Text: "email addresses, phone numbers, contacts, or address books;"},
					{Text: "precise location (GPS) data — all EXIF and GPS metadata are automatically stripped from uploaded images on our server;"},
					{Text: "advertising identifiers (IDFA / AAID), third-party ad networks, or behavioral tracking profiles."},
				},
			},
			{
				Heading:    "3. How We Use Information",
				Paragraphs: []string{"We use your information solely to provide and secure Nuri's core features:"},
				Items: []policyItem{
					{Text: "connecting you privately with your chosen partner;"},
					{Text: "delivering photos, drawings, notes, reactions, and mood updates in real time and to your home screen widget;"},
					{Text: "sending push notifications and silent widget refresh signals;"},
					{Text: "maintaining security, preventing abuse, and troubleshooting technical issues."},
				},
			},
			{
				Heading: "4. Device Permissions",
				Items: []policyItem{
					{Strong: "Camera:", Text: "accessed only when you choose to take a photo moment."},
					{Strong: "Photo Library:", Text: "accessed only when you select a photo for a moment or your profile avatar."},
					{Strong: "Notifications:", Text: "optional permission to notify you of new moments and keep your home screen widget up to date."},
				},
			},
			{
				Heading: "5. Data Security & Encryption",
				Items: []policyItem{
					{Strong: "Encryption in transit:", Text: "all network communication between the app and our servers is encrypted via HTTPS/TLS."},
					{Strong: "Encryption at rest:", Text: "uploaded photos, drawings, and avatars are encrypted on disk using AES-256-GCM and served exclusively via short-lived HMAC-signed URLs."},
					{Strong: "Metadata stripping:", Text: "images are re-encoded server-side to remove all EXIF and GPS metadata automatically."},
					{Strong: "Privacy-safe push payloads:", Text: "note text, mood text, and signed media URLs are not exposed in push notification payloads sent through third-party push gateways."},
				},
			},
			{
				Heading:    "6. Third-Party Service Providers",
				Paragraphs: []string{"We never sell, rent, or share your personal data with advertisers or data brokers. We rely only on essential platform push infrastructure:"},
				Items: []policyItem{
					{Strong: "Google Firebase Cloud Messaging (FCM)", Text: "and Apple Push Notification service (APNs) — used solely to deliver push notifications and widget sync signals."},
				},
			},
			{
				Heading: "7. Data Retention & Account Deletion",
				Items: []policyItem{
					{Strong: "Ephemeral moments:", Text: "sending a new moment replaces your previous moment and deletes the previous media files from storage."},
					{Strong: "Unpairing:", Text: "ending a pair immediately deletes all shared moments, reactions, moods, and associated media files."},
					{Strong: "Automatic cleanup:", Text: fmt.Sprintf("inactive unpaired accounts are automatically deleted after %d days of inactivity; expired pair requests are deleted after 24 hours.", h.inactiveUserDays)},
				},
				Highlight: "You can permanently delete your account at any time directly inside the app: Profile → Edit Profile → Delete Account. This immediately and irreversibly deletes your profile, avatar, pair link, moments, reactions, moods, and all encrypted media files from our servers.",
			},
			{
				Heading:    "8. Children's Privacy",
				Paragraphs: []string{"Nuri is not intended for children under the age of 13 (or the applicable minimum age of digital consent in your jurisdiction). We do not knowingly collect personal information from children. If you believe a child has provided us with data, please contact us so we can delete it promptly."},
			},
			{
				Heading:    "9. Your Rights & Policy Updates",
				Paragraphs: []string{"You may edit your profile name or avatar, revoke camera/photo/notification permissions in your device settings, or permanently delete your account and all data at any time.", "We may update this Privacy Policy from time to time. The latest version will always be published on this page with an updated effective date."},
			},
		},
		ContactHeading: "10. Contact Us",
		ContactText:    "If you have any questions about this Privacy Policy or data deletion requests, please contact us at",
		SupportEmail:   h.supportEmail,
		Year:           policyYear,
		FooterNote:     "Privacy Policy",
	}
}

func (h *LegalHandler) privacyDataKK() privacyPageData {
	return privacyPageData{
		Lang:           "kk",
		Badge:          "Құпиялылық және деректерді қорғау",
		PageTitle:      "Құпиялылық саясаты",
		EffectiveLabel: "Күшіне ену күні",
		EffectiveDate:  policyEffectiveKK,
		Lead:           "Nuri қолданбасы жұптарға арналған жеке кеңістік ретінде жасалған. Біз тек сәттермен бөлісу, виджеттерді жаңарту және хабарландырулар жіберу үшін қажетті ең аз деректерді ғана жинаймыз, жарнамалық трекерлерді қолданбаймыз және деректеріңізді ешқашан сатпаймыз.",
		Sections: []policySection{
			{
				Heading:    "1. Біз қандай деректерді жинаймыз",
				Paragraphs: []string{"Nuri электрондық пошта, телефон нөмірі немесе құпия сөзсіз жұмыс істейді. Алғаш іске қосқанда құрылғыға байланыстырылған анонимді аккаунт кездейсоқ криптографиялық токен арқылы жасалады (серверде тек оның хэші сақталады)."},
				Items: []policyItem{
					{Strong: "Профиль деректері:", Text: "таңдаған атыңыз, міндетті емес аватар және құрылғының уақыт белдеуі (күндер сериясын дәл есептеу үшін)."},
					{Strong: "Жұп деректері:", Text: "серіктеспен қосылуға арналған уақытша 8 таңбалы шақыру коды және қарым-қатынастың басталу күні (міндетті емес)."},
					{Strong: "Сәттер контенті:", Text: "тек серіктесіңізбен бөлісетін фотосуреттер, суреттер, қысқа жазбалар, эмодзи-реакциялар және көңіл-күй күйлері."},
					{Strong: "Техникалық деректер:", Text: "құрылғы платформасы (iOS немесе Android), push-хабарландыру токені (FCM/APNs) және қызметті қорғау әрі тұрақты жұмысы үшін серверлік журналдар (IP-мекенжай және сұрау уақыты)."},
				},
			},
			{
				Heading:    "2. Біз қандай деректерді ЖИНАМАЙМЫЗ",
				Paragraphs: []string{"Біз мына деректерді сұрамаймыз және жинамаймыз:"},
				Items: []policyItem{
					{Text: "электрондық пошта мекенжайлары, телефон нөмірлері және байланыстар тізімі;"},
					{Text: "дәл геолокация (GPS) деректері — жүктелген барлық суреттерден EXIF және GPS метадеректері серверде автоматты түрде жойылады;"},
					{Text: "жарнамалық идентификаторлар (IDFA / AAID), үшінші тарап жарнама желілері және бақылау трекерлері."},
				},
			},
			{
				Heading:    "3. Деректерді пайдалану мақсаты",
				Paragraphs: []string{"Жиналған деректер тек қолданбаның негізгі мүмкіндіктері үшін қолданылады:"},
				Items: []policyItem{
					{Text: "екі пайдаланушы (жұп) арасында жеке байланыс орнату;"},
					{Text: "фотосуреттерді, суреттерді, жазбаларды, реакциялар мен көңіл-күйді нақты уақытта және басты экран виджетіне жеткізу;"},
					{Text: "push-хабарландырулар жіберу және виджетті фондық режимде жаңарту;"},
					{Text: "спамнан қорғау, сұраулар жиілігін шектеу және қызмет қауіпсіздігін қамтамасыз ету."},
				},
			},
			{
				Heading: "4. Құрылғы рұқсаттары",
				Items: []policyItem{
					{Strong: "Камера:", Text: "тек серіктеске жіберу үшін фото түсірген кезде қолданылады."},
					{Strong: "Фото және галерея:", Text: "тек сәтке немесе профиль аватарына сурет таңдау үшін қолданылады."},
					{Strong: "Хабарландырулар:", Text: "жаңа сәттер туралы ескертулер алу және виджетті жаңарту үшін міндетті емес рұқсат."},
				},
			},
			{
				Heading: "5. Деректерді қорғау және шифрлау",
				Items: []policyItem{
					{Strong: "Тасымалдау кезінде шифрлау:", Text: "қолданба мен сервер арасындағы барлық деректер алмасу HTTPS/TLS арқылы қорғалған."},
					{Strong: "Сақтау кезінде шифрлау:", Text: "фотосуреттер, суреттер және аватарлар дискіде AES-256-GCM алгоритмімен шифрланады және тек шектеулі мерзімі бар HMAC-қол қойылған сілтемелер арқылы беріледі."},
					{Strong: "Метадеректерді жою:", Text: "суреттер жүктелген кезде серверде EXIF және GPS деректері толық өшіріледі."},
					{Strong: "Қауіпсіз push-хабарландырулар:", Text: "жазбалар мәтіні, көңіл-күй мәтіні және суреттерге сілтемелер push-шлюздер арқылы ашық түрде жіберілмейді."},
				},
			},
			{
				Heading:    "6. Үшінші тарап қызметтері",
				Paragraphs: []string{"Біз жеке деректеріңізді жарнама берушілерге немесе деректер брокерлеріне сатпаймыз және бермейміз. Тек хабарландыру жеткізуге арналған жүйелік қызметтер қолданылады:"},
				Items: []policyItem{
					{Strong: "Google Firebase Cloud Messaging (FCM)", Text: "және Apple Push Notification service (APNs) — тек push-хабарландырулар мен виджет жаңарту сигналдарын жеткізу үшін."},
				},
			},
			{
				Heading: "7. Деректерді сақтау және жою",
				Items: []policyItem{
					{Strong: "Сәттерді жаңарту:", Text: "жаңа сәт жіберу алдыңғысын алмастырады, ал ескі сурет файлдары серверден жойылады."},
					{Strong: "Жұпты ажырату:", Text: "байланысты аяқтағанда барлық ортақ сәттер, реакциялар, көңіл-күй және медиафайлдар дереу жойылады."},
					{Strong: "Автоматты тазалау:", Text: fmt.Sprintf("жұпсыз белсенді емес аккаунттар %d күннен кейін автоматты түрде жойылады; мерзімі өткен жұптасу сұраулары 24 сағаттан кейін өшіріледі.", h.inactiveUserDays)},
				},
				Highlight: "Аккаунтты кез келген уақытта қолданбаның ішінен өшіруге болады: «Профиль → Профильді өңдеу → Аккаунтты өшіру». Профиль деректері, аватар, сәттер, реакциялар, көңіл-күй және барлық шифрланған файлдар серверлерімізден дереу әрі қайтарымсыз жойылады.",
			},
			{
				Heading:    "8. Балалардың құпиялылығы",
				Paragraphs: []string{"Nuri қолданбасы 13 жасқа толмаған балаларға (немесе сіздің еліңіздегі цифрлық келісімнің ең төменгі жасына) арналмаған. Біз балалардың деректерін саналы түрде жинамаймыз."},
			},
			{
				Heading:    "9. Құқықтарыңыз және саясаттағы өзгерістер",
				Paragraphs: []string{"Сіз кез келген уақытта атыңызды, аватарыңызды, хабарландыру баптауларын өзгерте аласыз, құрылғы баптауларында рұқсаттарды қайтарып ала аласыз немесе аккаунт пен барлық деректерді толық жоя аласыз.", "Біз осы Құпиялылық саясатын мезгіл-мезгіл жаңарта аламыз. Өзекті нұсқа әрдайым осы бетте жарияланады."},
			},
		},
		ContactHeading: "10. Байланыс",
		ContactText:    "Құпиялылық немесе деректерді жою бойынша сұрақтарыңыз болса, бізге жазыңыз:",
		SupportEmail:   h.supportEmail,
		Year:           policyYear,
		FooterNote:     "Құпиялылық саясаты",
	}
}
