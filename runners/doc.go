// Package runners holds a replica's docinfer job runners, one per processing profile, looked up by
// the profile's versioned name, over the one docproc dispatcher they share: what a worker runs a
// job through.
//
// [New] takes a [Config]: the working directory the dispatcher works under, docproc's assembled
// run settings, the routes the replica excludes, the stage builder, the opener of docproc's index,
// the content store, the pipelines, and the checkpoint interval. It refuses a working directory
// that doesn't exist or isn't a directory, and opens nothing. [Set.Start], which the lifecycle
// runs at startup once the pipelines have started, empties the working directory's contents,
// never the directory itself, since a process that died left its files there; builds docproc's
// stages from the run settings with the excluded routes and an empty tool Env; logs the stage
// table, one record per tool and one per route; opens the index; builds the dispatcher; and
// builds one docinfer job.Runner per pipeline. It requires no route: a route without its tools
// has no processor, which its stage row says. [Set.Runner] looks a runner up by its profile's
// versioned name, [Set.Names] lists the names, and [Set.Shutdown] closes the index. The package
// imports no provider and nothing of the service's composition root.
package runners
