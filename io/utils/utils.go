package utils

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"strconv"
	"time"
	"log/slog"

	"github.com/sisoputnfrba/tp-golang/io/globals"
)

// CONFIGURACION
func IniciarConfiguracion() error {
	configFile, err := os.Open("configsIO/config.json")
	if err != nil {
		return err
	}
	defer configFile.Close()

	jsonParser := json.NewDecoder(configFile)
	if err := jsonParser.Decode(globals.ClientConfig); err != nil {
		return err
	}
	return nil
}

func LevantarServidorHTTP(puerto int, mux *http.ServeMux) {
	go func() {
		Logger.Debug("CPU escuchando en el puerto", "puerto", puerto)
		if err := http.ListenAndServe(":"+strconv.Itoa(puerto), mux); err != nil {
			Logger.Error("Error al iniciar servidor HTTP:", "error", err.Error())
		}
	}()
}

//LOGGER
var Logger *slog.Logger

func ConfigurarLogger() {
	nombreArchivo := "logs/memoria.log"

	err := os.MkdirAll("logs", os.ModePerm)
	if err != nil {
		Logger.Error("No se pudo crear carpeta de logs", "error", err)
		panic(err)
	}

	logFile, err := os.OpenFile(nombreArchivo, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0666)
	if err != nil {
		Logger.Error("No se pudo abrir el archivo de log", "archivo", nombreArchivo, "error", err)
		panic(err)
	}
	
	logLevel := slog.LevelInfo
	switch globals.ClientConfig.LogLevel {
	case "DEBUG":
		logLevel = slog.LevelDebug
	case "INFO":
		logLevel = slog.LevelInfo
	case "WARN":
		logLevel = slog.LevelWarn
	case "ERROR":
		logLevel = slog.LevelError
	default:
		logLevel = slog.LevelInfo
	}

	handler := slog.NewTextHandler(io.MultiWriter(os.Stdout, logFile), &slog.HandlerOptions{
		Level:     logLevel,
		AddSource: false,
	})

	Logger = slog.New(handler)
	Logger.Info("Logger de memoria iniciado correctamente")
}


//INICIAR MODULO
func IniciarServidor() {
	globals.ClientConfig = &globals.Config{}
	err := IniciarConfiguracion()
	ConfigurarLogger()
	if err != nil {
		Logger.Error(fmt.Sprintf("No se pudo cargar la configuracion: %s", err.Error()))
	}
	mux := http.NewServeMux()

	Logger.Debug("IO iniciado ")
	err = http.ListenAndServe(":"+strconv.Itoa(globals.ClientConfig.PortIO), mux)

	if err != nil {
		Logger.Error("Error al conectarse con el servidor")
	}
}

// MODULO IO

//1) envio nombre, ip y puerto del IO al Kernel
//2) recibo pid y tiempo
//3) envio mensaje de finalización al Kernel, (pid, nombre y bool (1 si finalizó, 0 si no finalizó))

func SolicitudEjecucionHandler(w http.ResponseWriter, r *http.Request) {
	var solicitud globals.SolicitudIO

	// Intentamos decodificar el JSON recibido en el cuerpo de la solicitud HTTP
	if err := json.NewDecoder(r.Body).Decode(&solicitud); err != nil {
		// En caso de error, respondemos con 400 Bad Request
		http.Error(w, "Error al decodificar la solicitud", http.StatusBadRequest)
		Logger.Error("Error al decodificar JSON", "error", err)
		return
	}

	// Log de inicio de I/O
	Logger.Info("Inicio de IO", "PID", solicitud.PID, "Tiempo", solicitud.Tiempo)

	// Simulación del tiempo de I/O
	time.Sleep(time.Duration(solicitud.Tiempo) * time.Millisecond)

	// Log de fin de I/O
	Logger.Info("Fin de IO", "PID", solicitud.PID)

	// Notificación explícita al Kernel
	if err := NotificarFinIO(globals.ClientConfig.IPKernel, globals.ClientConfig.PortKernel, solicitud.PID); err != nil {
		Logger.Error("Error notificando fin de IO al Kernel", "error", err)
	}
	
	// Respuesta de éxito
	respuesta := map[string]string{"status": "OK", "message": "Operación I/O completada"}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(respuesta)
}

func EnviarHandshake(ip string, puerto int, handshake globals.Handshake) error {
	body, err := json.Marshal(handshake)
	if err != nil {
		Logger.Error("error codificando handshake", "error", err)
		return err
	}

	url := fmt.Sprintf("http://%s:%d/handshake", ip, puerto)
	resp, err := http.Post(url, "application/json", bytes.NewBuffer(body))
	if err != nil {
		Logger.Error("error enviando handshake", "ip", ip, "puerto", puerto, "error", err)
		return err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		Logger.Error("respuesta no exitosa del servidor", "status", resp.Status)
		return fmt.Errorf("respuesta no exitosa: %s", resp.Status)
	}

	Logger.Info("respuesta del servidor", "status", resp.Status)
	return nil
}

// Realizar Handshake con el Kernel
func RealizarHandshake(nombre string) {
	handshake := globals.Handshake{
		Nombre: nombre,
		IP:     globals.ClientConfig.IPIO,
		Puerto: globals.ClientConfig.PortIO,
	}

	Logger.Info("Enviando handshake al Kernel...")
	if err := EnviarHandshake(globals.ClientConfig.IPKernel, globals.ClientConfig.PortKernel, handshake); err != nil {
		Logger.Error("Error enviando handshake", "error", err)
	}
}

func NotificarFinIO(ip string, puerto int, pid int) error {
	mensaje := fmt.Sprintf("IO finalizó para PID %d", pid)
	return EnviarMensaje(ip, puerto, mensaje)
}


func EnviarMensaje(ip string, puerto int, mensajeTxt string) error {
	mensaje := globals.Mensaje{Mensaje: mensajeTxt}
	body, err := json.Marshal(mensaje)
	if err != nil {
		Logger.Error("error codificando mensaje", "error", err)
		return err
	}

	url := fmt.Sprintf("http://%s:%d/mensaje", ip, puerto)
	resp, err := http.Post(url, "application/json", bytes.NewBuffer(body))
	if err != nil {
		Logger.Error("error enviando mensaje", "ip", ip, "puerto", puerto, "error", err)
		return err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		Logger.Error("respuesta no exitosa del servidor", "status", resp.Status)
		return fmt.Errorf("respuesta no exitosa: %s", resp.Status)
	}

	Logger.Info("respuesta del servidor", "status", resp.Status)
	return nil
}

