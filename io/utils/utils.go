package utils

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"
	"log"

	"github.com/sisoputnfrba/tp-golang/io/globals"
	"github.com/sisoputnfrba/tp-golang/utils/colorLogs"
)

// MODULO IO

//1) envio nombre, ip y puerto del IO al Kernel
//2) recibo pid y tiempo
//3) envio mensaje de finalizacion al Kernel, (pid, nombre y bool (1 si finalizo, 0 si no finalizo))

func RealizarHandshakeInicial() {
	handshake := globals.HandshakeInicial{
		Nombre: globals.NombreIO,
		IP:     globals.ClientConfig.IPIO,
		Puerto: globals.ClientConfig.PortIO,
	}

	Logger.Info("Enviando handshake al Kernel...")
	if err := EnviarHandshakeKernel(handshake); err != nil {
		Logger.Error("Error enviando handshake", "error", err)
	}
}

func EnviarHandshakeKernel(handshake globals.HandshakeInicial) error {
	ipKernel := globals.ClientConfig.IPKernel
	puertoKernel := globals.ClientConfig.PortKernel

	body, err := json.Marshal(handshake)
	if err != nil {
		Logger.Error("error codificando handshake", "error", err)
		return err
	}

	url := fmt.Sprintf("http://%s:%d/registrar-io", ipKernel, puertoKernel)
	resp, err := http.Post(url, "application/json", bytes.NewBuffer(body))
	if err != nil {
		Logger.Error("error enviando handshake", "ip", ipKernel, "puerto", puertoKernel, "error", err)
		return err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		Logger.Error("respuesta no exitosa del servidor", "status", resp.Status)
		return fmt.Errorf("respuesta no exitosa: %s", resp.Status)
	}

	Logger.Debug("respuesta del servidor", "status", resp.Status)
	return nil
}

func SolicitudEjecucionHandler(w http.ResponseWriter, r *http.Request) {
	var solicitud globals.SolicitudIO

	globals.MutexSolicitud.Lock()
	if globals.HaySolicitudActiva {
		globals.MutexSolicitud.Unlock()
		http.Error(w, "Ya hay una solicitud de IO en curso", http.StatusConflict)
		Logger.Warn("Solicitud rechazada: ya hay una solicitud activa")
		return
	}
	globals.MutexSolicitud.Unlock()

	if err := json.NewDecoder(r.Body).Decode(&solicitud); err != nil {
		http.Error(w, "Error al decodificar la solicitud", http.StatusBadRequest)
		Logger.Error("Error al decodificar JSON", "error", err)
		return
	}
	defer r.Body.Close()

	globals.MutexSolicitud.Lock()
	globals.SolicitudGuardada = solicitud
	globals.HaySolicitudActiva = true
	globals.MutexSolicitud.Unlock()

	Logger.Info(fmt.Sprintf("## PID:  <%d> - Inicio de IO - Tiempo: <%d>", solicitud.PID, solicitud.Tiempo))

	done := make(chan struct{})

	go func() {
	for restante := solicitud.Tiempo; restante > 0; restante -= 100 {
		totalSegundos := restante / 1000
		minutos := totalSegundos / 60
		segundos := totalSegundos % 60

		fmt.Printf("\r\033[K PID %d - IO en curso... quedan %d min %d seg (%d ms)", solicitud.PID, minutos, segundos, restante)
		os.Stdout.Sync()
		time.Sleep(100 * time.Millisecond)
	}
	fmt.Printf("\r\033[K PID %d - IO en curso... quedan 0 min 0 seg (0 ms)\n", solicitud.PID)
	close(done)
	}()

select {
	case <-done:
		Logger.Info(fmt.Sprintf("## PID: <%d> - Fin de IO", solicitud.PID))
		if err := NotificarFinIO(globals.SolicitudGuardada.PID, true); err != nil {
			Logger.Error("Error notificando fin de IO al Kernel", "error", err)
		}
		globals.MutexSolicitud.Lock()
		globals.SolicitudGuardada.PID = -1
		globals.MutexSolicitud.Unlock()
	case <-globals.CtxGlobal.Done():
		Logger.Warn(fmt.Sprintf("PID %d - IO interrumpido por senial de cierre", solicitud.PID))
		// No se notifica al kernel aqui, porque ya lo hace EscucharFinalizacionControlada
		return
	}

	w.WriteHeader(http.StatusOK)
}

func EscucharFinalizacionControlada(cancel context.CancelFunc) {
	sigs := make(chan os.Signal, 1)
	signal.Notify(sigs, syscall.SIGINT, syscall.SIGTERM)

	sig := <-sigs
	Logger.Debug("Senial recibida", "signal", sig.String())

	globals.MutexSolicitud.Lock()
	if !globals.HaySolicitudActiva {
		globals.MutexSolicitud.Unlock()
		Logger.Debug("No hay solicitud activa, se enviara un aviso a kernel y luego se terminara")
		err := NotificarFinIO(-1, false)
		if err != nil {
			Logger.Error("Error notificando fin de IO", "error", err)
		}
		Logger.Debug(fmt.Sprintf("Notificando al Kernel que no había solicitud activa (PID = %d, Finalizo = %t)", (-1), false))
		cancel()
		return
	}
	globals.MutexSolicitud.Unlock()

	if err := NotificarFinIO(globals.SolicitudGuardada.PID, false); err != nil {
		Logger.Error("Error notificando fin de IO", "error", err)
	}
	Logger.Debug("Finalizando IO de forma controlada")

	cancel()
}

func NotificarFinIO(pid int, finalizo bool) error {

	globals.MutexSolicitud.Lock()
	defer globals.MutexSolicitud.Unlock()

	mensaje := globals.RespuestaIO{
		PID:      pid,
		Nombre:   globals.NombreIO,
		Finalizo: finalizo, // true si finalizó, false si no finalizó
		Puerto:   globals.ClientConfig.PortIO,
	}

	body, err := json.Marshal(mensaje)
	if err != nil {
		Logger.Error("error codificando mensaje", "error", err)
		return err
	}
	ipKernel := globals.ClientConfig.IPKernel
	puertoKernel := globals.ClientConfig.PortKernel

	url := fmt.Sprintf("http://%s:%d/respuesta-io", ipKernel, puertoKernel)
	resp, err := http.Post(url, "application/json", bytes.NewBuffer(body))
	if err != nil {
		Logger.Error("error enviando mensaje", "ip", ipKernel, "puerto", puertoKernel, "error", err)
		return err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		Logger.Error("respuesta no exitosa del servidor", "status", resp.Status)
		return fmt.Errorf("respuesta no exitosa: %s", resp.Status)
	}

	globals.HaySolicitudActiva = false
	globals.SolicitudGuardada = globals.SolicitudIO{}

	Logger.Debug("respuesta del servidor", "status", resp.Status)
	return nil
}

// CONFIGURACION DE LOGS - INICIALIZACION DE MODULO
//LOGS

// Logger global
var Logger *slog.Logger

// Inicializa el logger global con consola coloreada + archivo con identificador único
func ConfigurarLogger(nombreModulo string, identificador string, nivel string) {
	logLevel := parsearNivel(nivel)

	// Crear carpeta de logs
	if err := os.MkdirAll("logs", os.ModePerm); err != nil {
		panic(fmt.Errorf("no se pudo crear carpeta de logs: %w", err))
	}

	// Abrir archivo logs/<modulo>_<id>.log
	nombreArchivo := fmt.Sprintf("logs/%s_%s(%d).log", nombreModulo, identificador, globals.ClientConfig.PortIO)
	archivo, err := os.OpenFile(nombreArchivo, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0666)
	if err != nil {
		panic(fmt.Errorf("no se pudo abrir archivo de log %s: %w", nombreArchivo, err))
	}

	// Handler para archivo
	handlerArchivo := slog.NewTextHandler(archivo, &slog.HandlerOptions{
		Level: logLevel,
	})

	// Handler para consola con colores
	colorHandler := &colorLogs.ColorHandler{
		Handler: slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{
			Level: logLevel,
		}),
	}

	// Handler combinado
	handler := &colorLogs.TeeHandler{
		Handlers: []slog.Handler{
			colorHandler,
			handlerArchivo,
		},
	}

	// Crear logger global
	Logger = slog.New(handler)
	Logger.Debug("Logger iniciado correctamente", "modulo", nombreModulo, "id", identificador)
}

// Mapeo de string a slog.Level
func parsearNivel(n string) slog.Level {
	switch strings.ToUpper(n) {
	case "DEBUG":
		return slog.LevelDebug
	case "INFO":
		return slog.LevelInfo
	case "WARN":
		return slog.LevelWarn
	case "ERROR":
		return slog.LevelError
	default:
		return slog.LevelInfo
	}
}

// CONFIGURACION
// INICIAR MODULO
func IniciarServidor() {
	// Crear contexto cancelable
	ctx, cancel := context.WithCancel(context.Background())
	globals.CtxGlobal = ctx

	defer cancel()

	// Manejo de señales
	go EscucharFinalizacionControlada(cancel)

	// Crear y configurar servidor HTTP
	srv := &http.Server{
		Addr:    fmt.Sprintf(":%d", globals.ClientConfig.PortIO),
		Handler: http.DefaultServeMux, // Usa el DefaultServeMux donde ya registraste rutas
	}

	log.Println("IO iniciado")

	RealizarHandshakeInicial()
	// Iniciar servidor en una goroutine
	go func() {
		Logger.Debug("IO escuchando en el puerto", "puerto", globals.ClientConfig.PortIO)
		if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			Logger.Error("Error al iniciar el servidor HTTP:", "error", err.Error())
		}
	}()

	// Esperar cancelacion (por señal)
	<-ctx.Done()

	ctxTimeout, cancelTimeout := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancelTimeout()

	if err := srv.Shutdown(ctxTimeout); err != nil {
		Logger.Error("Error al cerrar el servidor HTTP:", "error", err.Error())
	} else {
		Logger.Info("Shutdown finalizado correctamente. Proceso IO terminado.")
	}
}

func IniciarConfiguracion() error {
	configFile, err := os.Open("config/config.json")
	if err != nil {
		return err
	}
	defer configFile.Close()

	globals.ClientConfig = &globals.Config{}

	jsonParser := json.NewDecoder(configFile)
	if err := jsonParser.Decode(globals.ClientConfig); err != nil {
		return err
	}
	return nil
}
