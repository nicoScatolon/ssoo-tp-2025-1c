package utils

import (
	//"bytes"
	//"encoding/json"
	//"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"strconv"

	"github.com/sisoputnfrba/tp-golang/kernel/globals"
	"github.com/sisoputnfrba/tp-golang/utils/connectionUtils"
)


func ConfigurarLogger() {
	logFile, err := os.OpenFile("logsKernel.log", os.O_CREATE|os.O_APPEND|os.O_RDWR, 0666)
	if err != nil {
		panic(err)
	}
	mw := io.MultiWriter(os.Stdout, logFile)
	log.SetOutput(mw)
}

func EnviarMensajeMemoria() {

	if globals.ClientConfig == nil {
		log.Fatal("No se puede establecer conexión, configuración no inicializada.")

	}
	log.Printf("Kernel escuchando en puerto: %d", globals.ClientConfig.PortKernel)
	log.Printf("Enviando Mensaje a Memoria...")

	connectionUtils.EnviarMensaje(globals.ClientConfig.IPMemory, globals.ClientConfig.PortMemory, "Hola Memoria, Soy el Modulo de Kernel")
}
func IniciarServidor() {

	globals.ClientConfig = &globals.Config{}
	err := connectionUtils.IniciarConfiguracion("configKernel/config.json", globals.ClientConfig)

	if err != nil {
		log.Fatalf("No se pudo cargar la configuración: %s", err.Error())
	}

	mux := http.NewServeMux()
	mux.HandleFunc("/mensaje", connectionUtils.RecibirMensaje)
	mux.HandleFunc("/handshake", connectionUtils.RecibirHandshake)

	log.Printf("Kernel iniciado ")

	go func() {
		if err :=
			http.ListenAndServe(":"+strconv.Itoa(globals.ClientConfig.PortKernel), mux); err != nil { // Funcion bloqueante, espera indefinidamente hasta que reciba un mensaje
			log.Fatalf("Error al iniciar servidor HTTP: %s", err.Error())
		}
	}()
	EnviarMensajeMemoria()
	// err = http.ListenAndServe(":"+strconv.Itoa(globals.ClientConfig.PortKernel), mux) // Funcion bloqueante, espera indefinidamente hasta que reciba un mensaje
	// log.Fatalf("Error al iniciar servidor HTTP: %s", err.Error())

	if err != nil {
		log.Fatalf("Error al conectarse con el servidor")
	}
	select {}
}

