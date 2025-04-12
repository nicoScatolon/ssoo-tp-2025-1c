package main

import (
	"github.com/sisoputnfrba/tp-golang/io/globals"
	"github.com/sisoputnfrba/tp-golang/io/utils"

	"log"
)

func main() {
	utils.ConfigurarLogger()

	// loggear "Hola soy un log" usando la biblioteca log
	//config := utils.IniciarConfiguracion("config.json")
	
	
	globals.ClientConfig = utils.IniciarConfiguracion("config.json")
	
	// validar que la config este cargada correctamente
	if globals.ClientConfig == nil {
		log.Fatalf("No se puede cargar la configuración")
	}
	
	// loggeamos el valor de la config
	log.Println("Mensaje configurado: ",globals.ClientConfig.Mensaje)
	
	// ADVERTENCIA: Antes de continuar, tenemos que asegurarnos que el servidor esté corriendo para poder conectarnos a él
	
	// enviar un mensaje al servidor con el valor de la config
	log.Println("Enciando Mensaje al servidor...")
	utils.EnviarMensaje(globals.ClientConfig.Ip, globals.ClientConfig.Puerto, globals.ClientConfig.Mensaje)

}