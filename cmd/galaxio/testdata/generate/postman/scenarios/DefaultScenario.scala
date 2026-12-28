package com.example.perf.scenarios

import io.gatling.core.Predef._
import io.gatling.core.structure.{ChainBuilder, ScenarioBuilder}
import com.example.perf.cases._
import com.example.perf.feeders._

object DefaultScenario {
  def apply(): ScenarioBuilder = new DefaultScenario().scn
}

class DefaultScenario {

  val chain: ChainBuilder = feed(DefaultFeeder.default)
    .exec(DefaultActions.healthCheck)

  val scn: ScenarioBuilder = scenario("Default Scenario")
    .exec(chain)

}
