package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/mail"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

type Config struct {
	Host        string            `json:"Host"`
	Port        string            `json:"Port"`
	Broker      BrokerConfig      `json:"Broker"`
	Providers   ProvidersConfig   `json:"Providers"`
	TelegramBot TelegramBotConfig `json:"TelegramBot"`
	Templates   TemplatesConfig   `json:"Templates"`
}

type BrokerConfig struct {
	Host             string            `json:"Host"`
	User             string            `json:"User"`
	Password         string            `json:"Password"`
	PasswordEnv      string            `json:"PasswordEnv"`
	ExchangeName     string            `json:"ExchangeName"`
	AuthExchangeName string            `json:"AuthExchangeName"`
	ExchangeKind     string            `json:"ExchangeKind"`
	ConsumeQueue     string            `json:"ConsumeQueue"`
	PrefetchCount    int               `json:"PrefetchCount"`
	RoutingKeys      BrokerRoutingKeys `json:"RoutingKeys"`
}

type BrokerRoutingKeys struct {
	DeliveryRequested           string `json:"DeliveryRequested"`
	DeliveryResult              string `json:"DeliveryResult"`
	TelegramConnectionRequested string `json:"TelegramConnectionRequested"`
}

type ProvidersConfig struct {
	Email    ChannelConfig `json:"Email"`
	Phone    PhoneConfig   `json:"Phone"`
	Push     ChannelConfig `json:"Push"`
	Telegram ChannelConfig `json:"Telegram"`
}

type TelegramBotConfig struct {
	Enabled              bool                    `json:"Enabled"`
	WebhookPath          string                  `json:"WebhookPath"`
	WebhookSecretEnv     string                  `json:"WebhookSecretEnv"`
	ConnectionRoutingKey string                  `json:"ConnectionRoutingKey"`
	MaxBodyBytes         int64                   `json:"MaxBodyBytes"`
	PublishTimeoutSec    int                     `json:"PublishTimeoutSec"`
	Presentation         TelegramBotPresentation `json:"Presentation"`
}

// TelegramBotPresentation contains operator-owned copy for the Bot UI. The
// delivery service stays domain-neutral while each deployment controls its
// name, welcome text and action labels.
type TelegramBotPresentation struct {
	StartTitle                map[string]string `json:"StartTitle"`
	StartBody                 map[string]string `json:"StartBody"`
	WelcomeTitle              map[string]string `json:"WelcomeTitle"`
	WelcomeBody               map[string]string `json:"WelcomeBody"`
	NotificationFallbackTitle map[string]string `json:"NotificationFallbackTitle"`
	NotificationFooter        map[string]string `json:"NotificationFooter"`
	OpenActionLabel           map[string]string `json:"OpenActionLabel"`
}

type ChannelConfig struct {
	Enabled          bool                     `json:"Enabled"`
	DefaultProvider  string                   `json:"DefaultProvider"`
	AllowedProviders []string                 `json:"AllowedProviders"`
	Adapters         map[string]AdapterConfig `json:"Adapters"`
}

type PhoneConfig struct {
	DefaultProviderChain []string                 `json:"DefaultProviderChain"`
	AllowedProviders     []string                 `json:"AllowedProviders"`
	Adapters             map[string]AdapterConfig `json:"Adapters"`
}

type AdapterConfig map[string]any

func (a AdapterConfig) String(key string) string {
	if a == nil {
		return ""
	}
	value, _ := a[key].(string)
	return value
}

func (a AdapterConfig) EnvString(key string) string {
	envName := a.String(key)
	if envName == "" {
		return ""
	}
	return os.Getenv(envName)
}

func (a AdapterConfig) Bool(key string) bool {
	if a == nil {
		return false
	}
	value, _ := a[key].(bool)
	return value
}

func (a AdapterConfig) Int(key string) int {
	if a == nil {
		return 0
	}
	switch value := a[key].(type) {
	case int:
		return value
	case float64:
		return int(value)
	case string:
		n, _ := strconv.Atoi(value)
		return n
	default:
		return 0
	}
}

type TemplatesConfig struct {
	DefaultLocale string                    `json:"DefaultLocale"`
	BaseDir       string                    `json:"BaseDir"`
	Items         map[string]TemplateConfig `json:"Items"`
}

type TemplateConfig struct {
	Subject           map[string]string `json:"Subject"`
	Body              map[string]string `json:"Body"`
	TextBody          map[string]string `json:"TextBody"`
	TextBodyFile      map[string]string `json:"TextBodyFile"`
	HtmlBody          map[string]string `json:"HtmlBody"`
	HtmlBodyFile      map[string]string `json:"HtmlBodyFile"`
	ContentType       string            `json:"ContentType"`
	RequiredVariables []string          `json:"RequiredVariables"`
}

func Load(path string) (*Config, error) {
	path = filepath.Clean(path)
	// #nosec G304 -- the config path is an operator-provided startup argument.
	f, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("config: open %q: %w", path, err)
	}
	defer f.Close()

	var cfg Config
	if err := json.NewDecoder(f).Decode(&cfg); err != nil {
		return nil, fmt.Errorf("config: decode %q: %w", path, err)
	}
	cfg.applyEnv()
	cfg.setDefaults()
	cfg.resolvePaths(path)
	for _, adapter := range cfg.Providers.Email.Adapters {
		if name := adapter.String("HTMLLayoutFile"); name != "" {
			layoutPath := name
			if !filepath.IsAbs(layoutPath) {
				layoutPath = filepath.Join(cfg.Templates.BaseDir, layoutPath)
			}
			data, err := os.ReadFile(filepath.Clean(layoutPath))
			if err != nil {
				return nil, fmt.Errorf("config: read email layout: %w", err)
			}
			layout := string(data)
			if strings.Count(layout, "{{body}}") != 1 || strings.Count(layout, "{{footer}}") != 1 {
				return nil, fmt.Errorf("config: email layout requires one body and footer slot")
			}
			adapter["HTMLLayout"] = layout
		}
		if raw := adapter["Brands"]; raw != nil {
			brands, ok := raw.(map[string]any)
			if !ok || len(brands) == 0 {
				return nil, fmt.Errorf("config: email Brands must be a nonempty object")
			}
			if _, ok := brands[adapter.String("DefaultBrand")]; !ok {
				return nil, fmt.Errorf("config: email DefaultBrand is not configured")
			}
			for _, rawBrand := range brands {
				value, ok := rawBrand.(map[string]any)
				if !ok {
					return nil, fmt.Errorf("config: invalid email brand")
				}
				brand := AdapterConfig(value)
				if _, err := mail.ParseAddress(brand.String("From")); err != nil {
					return nil, fmt.Errorf("config: invalid email brand From")
				}
				for _, key := range []string{"HTMLLayoutFile", "LogoFile"} {
					name := brand.String(key)
					if name == "" {
						return nil, fmt.Errorf("config: email brand requires %s", key)
					}
					if !filepath.IsAbs(name) {
						name = filepath.Join(cfg.Templates.BaseDir, name)
					}
					data, err := os.ReadFile(filepath.Clean(name))
					if err != nil {
						return nil, fmt.Errorf("config: read email brand %s: %w", key, err)
					}
					if key == "HTMLLayoutFile" {
						layout := string(data)
						if strings.Count(layout, "{{body}}") != 1 || strings.Count(layout, "{{footer}}") != 1 {
							return nil, fmt.Errorf("config: invalid email brand layout")
						}
						brand["HTMLLayout"] = layout
					} else {
						brand["LogoFile"] = filepath.Clean(name)
					}
				}
			}
		}
	}
	if err := cfg.Validate(); err != nil {
		return nil, err
	}
	return &cfg, nil
}

func (c *Config) applyEnv() {
	if v := os.Getenv("MESSAGE_DELIVERY_HOST"); v != "" {
		c.Host = v
	}
	if v := os.Getenv("MESSAGE_DELIVERY_PORT"); v != "" {
		c.Port = v
	}
	if v := os.Getenv("MESSAGE_DELIVERY_BROKER_HOST"); v != "" {
		c.Broker.Host = v
	}
	if v := os.Getenv("MESSAGE_DELIVERY_BROKER_USER"); v != "" {
		c.Broker.User = v
	}
	if c.Broker.PasswordEnv != "" {
		if v := os.Getenv(c.Broker.PasswordEnv); v != "" {
			c.Broker.Password = v
		}
	}
	if v := os.Getenv("MESSAGE_DELIVERY_BROKER_PASSWORD"); v != "" {
		c.Broker.Password = v
	}
	if v := os.Getenv("MESSAGE_DELIVERY_BROKER_PREFETCH"); v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			c.Broker.PrefetchCount = n
		}
	}
}

func (c *Config) setDefaults() {
	if c.Port == "" {
		c.Port = "8090"
	}
	if c.Broker.Host == "" {
		c.Broker.Host = "127.0.0.1:5672"
	}
	if c.Broker.User == "" {
		c.Broker.User = "guest"
	}
	if c.Broker.ExchangeName == "" {
		c.Broker.ExchangeName = "messages.events"
	}
	if c.Broker.ExchangeKind == "" {
		c.Broker.ExchangeKind = "topic"
	}
	if c.Broker.ConsumeQueue == "" {
		c.Broker.ConsumeQueue = "message.delivery.requests"
	}
	if c.Broker.PrefetchCount <= 0 {
		c.Broker.PrefetchCount = 8
	}
	if c.Broker.RoutingKeys.DeliveryRequested == "" {
		c.Broker.RoutingKeys.DeliveryRequested = "message.delivery.requested"
	}
	if c.Broker.RoutingKeys.DeliveryResult == "" {
		c.Broker.RoutingKeys.DeliveryResult = "message.delivery.result"
	}
	if c.Broker.RoutingKeys.TelegramConnectionRequested == "" {
		c.Broker.RoutingKeys.TelegramConnectionRequested = "notification.telegram.connection.requested"
	}
	if c.Providers.Email.DefaultProvider == "" {
		c.Providers.Email.DefaultProvider = "fake-email"
	}
	if len(c.Providers.Email.AllowedProviders) == 0 {
		c.Providers.Email.AllowedProviders = []string{c.Providers.Email.DefaultProvider}
	}
	if len(c.Providers.Phone.DefaultProviderChain) == 0 {
		c.Providers.Phone.DefaultProviderChain = []string{"telegram", "sms"}
	}
	if len(c.Providers.Phone.AllowedProviders) == 0 {
		c.Providers.Phone.AllowedProviders = c.Providers.Phone.DefaultProviderChain
	}
	if c.Providers.Push.DefaultProvider == "" {
		c.Providers.Push.DefaultProvider = "webpush"
	}
	if len(c.Providers.Push.AllowedProviders) == 0 {
		c.Providers.Push.AllowedProviders = []string{c.Providers.Push.DefaultProvider}
	}
	if c.Providers.Telegram.Enabled && c.Providers.Telegram.DefaultProvider == "" {
		c.Providers.Telegram.DefaultProvider = "telegram-bot"
	}
	if c.Providers.Telegram.Enabled && len(c.Providers.Telegram.AllowedProviders) == 0 {
		c.Providers.Telegram.AllowedProviders = []string{c.Providers.Telegram.DefaultProvider}
	}
	if c.TelegramBot.WebhookPath == "" {
		c.TelegramBot.WebhookPath = "/bot/webhook"
	}
	if c.TelegramBot.ConnectionRoutingKey == "" {
		c.TelegramBot.ConnectionRoutingKey = c.Broker.RoutingKeys.TelegramConnectionRequested
	}
	if c.TelegramBot.MaxBodyBytes <= 0 {
		c.TelegramBot.MaxBodyBytes = 1 << 20
	}
	if c.TelegramBot.PublishTimeoutSec <= 0 {
		c.TelegramBot.PublishTimeoutSec = 5
	}
	c.TelegramBot.Presentation = c.TelegramBot.Presentation.WithDefaults()
	if c.Templates.DefaultLocale == "" {
		c.Templates.DefaultLocale = "en"
	}
	if c.Templates.Items == nil {
		c.Templates.Items = map[string]TemplateConfig{}
	}
}

// WithDefaults fills missing localized strings without replacing deployment
// copy. The fallback remains generic so the message-delivery repository does
// not encode a particular product or brand.
func (presentation TelegramBotPresentation) WithDefaults() TelegramBotPresentation {
	presentation.StartTitle = mergeTelegramText(presentation.StartTitle, map[string]string{
		"en": "Welcome",
		"ru": "Добро пожаловать",
		"de": "Willkommen",
		"fr": "Bienvenue",
		"es": "Bienvenido",
	})
	presentation.StartBody = mergeTelegramText(presentation.StartBody, map[string]string{
		"en": "To connect notifications, open notification settings in the app and select Connect Telegram. If already connected, your connection is unchanged.",
		"ru": "Чтобы подключить уведомления, откройте настройки уведомлений в приложении и нажмите «Подключить Telegram». Если вы уже подключены, ваша привязка сохранена.",
		"de": "Um Benachrichtigungen zu verbinden, öffne in der App die Benachrichtigungseinstellungen und wähle „Telegram verbinden“. Ist die Verbindung bereits aktiv, bleibt sie unverändert.",
		"fr": "Pour activer les notifications, ouvrez les paramètres de notifications dans l’application et sélectionnez Connecter Telegram. Si la connexion existe déjà, elle reste inchangée.",
		"es": "Para conectar las notificaciones, abre los ajustes de notificaciones en la app y selecciona Conectar Telegram. Si ya estás conectado, tu conexión no cambia.",
	})
	presentation.WelcomeTitle = mergeTelegramText(presentation.WelcomeTitle, map[string]string{
		"en": "Telegram notifications connected",
		"ru": "Telegram-уведомления подключены",
		"de": "Telegram-Benachrichtigungen verbunden",
		"fr": "Notifications Telegram connectées",
		"es": "Notificaciones de Telegram conectadas",
	})
	presentation.WelcomeBody = mergeTelegramText(presentation.WelcomeBody, map[string]string{
		"en": "We will send important updates here. You can change notification settings in the app at any time.",
		"ru": "Сюда будут приходить важные обновления. Настройки уведомлений можно изменить в приложении в любое время.",
		"de": "Wir senden dir hier wichtige Neuigkeiten. Die Benachrichtigungseinstellungen kannst du jederzeit in der App ändern.",
		"fr": "Nous vous enverrons ici les informations importantes. Vous pouvez modifier les paramètres de notifications dans l’application à tout moment.",
		"es": "Aquí te enviaremos las novedades importantes. Puedes cambiar los ajustes de notificaciones en la app en cualquier momento.",
	})
	presentation.NotificationFallbackTitle = mergeTelegramText(presentation.NotificationFallbackTitle, map[string]string{
		"en": "New notification",
		"ru": "Новое уведомление",
		"de": "Neue Benachrichtigung",
		"fr": "Nouvelle notification",
		"es": "Nueva notificación",
	})
	presentation.NotificationFooter = mergeTelegramText(presentation.NotificationFooter, map[string]string{
		"en": "Notification delivery",
		"ru": "Уведомления",
		"de": "Benachrichtigungszustellung",
		"fr": "Envoi des notifications",
		"es": "Entrega de notificaciones",
	})
	presentation.OpenActionLabel = mergeTelegramText(presentation.OpenActionLabel, map[string]string{
		"en": "Open in app",
		"ru": "Открыть в приложении",
		"de": "In der App öffnen",
		"fr": "Ouvrir dans l’application",
		"es": "Abrir en la app",
	})
	return presentation
}

func mergeTelegramText(values, defaults map[string]string) map[string]string {
	merged := make(map[string]string, len(defaults)+len(values))
	for locale, value := range defaults {
		merged[locale] = value
	}
	for locale, value := range values {
		if value != "" {
			merged[locale] = value
		}
	}
	return merged
}

func (c *Config) resolvePaths(configPath string) {
	if c.Templates.BaseDir == "" || filepath.IsAbs(c.Templates.BaseDir) {
		return
	}
	c.Templates.BaseDir = filepath.Join(filepath.Dir(configPath), c.Templates.BaseDir)
}

func (c *Config) Validate() error {
	if c.Broker.Host == "" {
		return errors.New("config: Broker.Host must not be empty")
	}
	if c.Broker.ExchangeName == "" {
		return errors.New("config: Broker.ExchangeName must not be empty")
	}
	if c.Broker.AuthExchangeName == c.Broker.ExchangeName {
		return errors.New("config: Broker.AuthExchangeName must differ from Broker.ExchangeName")
	}
	if c.Broker.ConsumeQueue == "" {
		return errors.New("config: Broker.ConsumeQueue must not be empty")
	}
	if c.Broker.RoutingKeys.DeliveryRequested == "" {
		return errors.New("config: Broker.RoutingKeys.DeliveryRequested must not be empty")
	}
	if c.Broker.RoutingKeys.DeliveryResult == "" {
		return errors.New("config: Broker.RoutingKeys.DeliveryResult must not be empty")
	}
	if c.Broker.RoutingKeys.TelegramConnectionRequested == "" {
		return errors.New("config: Broker.RoutingKeys.TelegramConnectionRequested must not be empty")
	}
	if len(c.Providers.Email.AllowedProviders) == 0 {
		return errors.New("config: Providers.Email.AllowedProviders must not be empty")
	}
	if len(c.Providers.Phone.AllowedProviders) == 0 {
		return errors.New("config: Providers.Phone.AllowedProviders must not be empty")
	}
	if len(c.Providers.Phone.DefaultProviderChain) == 0 {
		return errors.New("config: Providers.Phone.DefaultProviderChain must not be empty")
	}
	if len(c.Providers.Push.AllowedProviders) == 0 {
		return errors.New("config: Providers.Push.AllowedProviders must not be empty")
	}
	if c.Providers.Telegram.Enabled && len(c.Providers.Telegram.AllowedProviders) == 0 {
		return errors.New("config: Providers.Telegram.AllowedProviders must not be empty when Telegram is enabled")
	}
	if c.Providers.Telegram.Enabled {
		providerName := c.Providers.Telegram.DefaultProvider
		if providerName == "" {
			return errors.New("config: Providers.Telegram.DefaultProvider must not be empty when Telegram is enabled")
		}
		adapter, exists := c.Providers.Telegram.Adapters[providerName]
		if !exists || !adapter.Bool("Enabled") {
			return fmt.Errorf("config: Providers.Telegram adapter %q must be enabled", providerName)
		}
		if adapter.String("Kind") == "telegram-bot" {
			tokenEnv := adapter.String("BotTokenEnv")
			if tokenEnv == "" || os.Getenv(tokenEnv) == "" {
				return fmt.Errorf("config: Providers.Telegram adapter %q must reference a configured bot token", providerName)
			}
		}
	}
	if c.TelegramBot.Enabled {
		if !c.Providers.Telegram.Enabled {
			return errors.New("config: Providers.Telegram must be enabled when TelegramBot is enabled")
		}
		if c.TelegramBot.WebhookPath == "" || c.TelegramBot.WebhookPath[0] != '/' {
			return errors.New("config: TelegramBot.WebhookPath must be an absolute path")
		}
		if c.TelegramBot.WebhookSecretEnv == "" || os.Getenv(c.TelegramBot.WebhookSecretEnv) == "" {
			return errors.New("config: TelegramBot.WebhookSecretEnv must reference a configured secret")
		}
		if c.TelegramBot.ConnectionRoutingKey == "" {
			return errors.New("config: TelegramBot.ConnectionRoutingKey must not be empty")
		}
	}
	if len(c.Templates.Items) == 0 {
		return errors.New("config: Templates.Items must not be empty")
	}
	return nil
}

func (c *Config) BrokerURL() string {
	u := url.URL{
		Scheme: "amqp",
		User:   url.UserPassword(c.Broker.User, c.Broker.Password),
		Host:   c.Broker.Host,
		Path:   "/",
	}
	return u.String()
}

func (c *Config) AllowedProvider(recipientType, provider string) bool {
	var allowed []string
	switch recipientType {
	case "email":
		allowed = c.Providers.Email.AllowedProviders
	case "phone":
		allowed = c.Providers.Phone.AllowedProviders
	case "push":
		allowed = c.Providers.Push.AllowedProviders
	case "telegram":
		allowed = c.Providers.Telegram.AllowedProviders
	default:
		return false
	}
	for _, candidate := range allowed {
		if candidate == provider {
			return true
		}
	}
	return false
}

func (c *Config) DefaultProviderChain(recipientType string) []string {
	switch recipientType {
	case "email":
		return []string{c.Providers.Email.DefaultProvider}
	case "phone":
		return append([]string(nil), c.Providers.Phone.DefaultProviderChain...)
	case "push":
		return []string{c.Providers.Push.DefaultProvider}
	case "telegram":
		return []string{c.Providers.Telegram.DefaultProvider}
	default:
		return nil
	}
}
