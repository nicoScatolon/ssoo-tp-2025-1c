package main

import (
	"log"
	"net/http"
	"strconv"

	"github.com/sisoputnfrba/tp-golang/io/globals"
	"github.com/sisoputnfrba/tp-golang/io/utils"
	"github.com/sisoputnfrba/tp-golang/utils/connectionUtils"
)

func main() {
	// Configura el logger global para mostrar mensajes con el formato deseado.
	utils.ConfigurarLogger()

	// Inicializa la variable global de configuración como un struct vacío.
	globals.ClientConfig = &globals.Config{}

	// Carga la configuración desde un archivo JSON.
	err := connectionUtils.IniciarConfiguracion("configsIO/config.json", globals.ClientConfig)
	if err != nil {
		log.Fatalf("No se pudo cargar la configuración: %s", err.Error())
	}

	puerto := globals.ClientConfig.PortIO

	log.Println("IO iniciado")

	// Crea un nuevo multiplexer HTTP (router de paths) para manejar las rutas.
	mux := http.NewServeMux()

	// Registra una función que manejará las solicitudes que lleguen a "/mensaje".
	mux.HandleFunc("/mensaje", connectionUtils.RecibirMensaje)

	log.Printf("IO escuchando en puerto: %d", puerto)

	//Se levanta el server en una GoRoutine (Averigurar como funciona y si está bien)
	go func() {
		if err :=
			http.ListenAndServe(":"+strconv.Itoa(puerto), mux); err != nil {
			log.Fatalf("Error al iniciar servidor HTTP: %s", err.Error())
		}
	}()

	log.Println("Enviando Mensaje al Kernel...")
	connectionUtils.EnviarMensaje(globals.ClientConfig.IPKernel, globals.ClientConfig.PortKernel, "Hola Kernel, Soy el Modulo de IO")
}
